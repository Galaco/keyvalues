package keyvalues

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

func file(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }

func TestReadFSResolvesBaseAndInclude(t *testing.T) {
	fsys := fstest.MapFS{
		// A HUD layout that overrides one element of a stock layout
		"resource/ui/hudlayout.res": file(`#base "../../scripts/hudlayout_base.res"
#include "extra.res"
"Resource/HudLayout.res"
{
	"HudHealth"
	{
		"xpos" "10"
	}
	"HudCustom"
	{
		"visible" "1"
	}
}`),
		"scripts/hudlayout_base.res": file(`"Base/HudLayout.res"
{
	"HudHealth"
	{
		"xpos" "16"
		"ypos" "400"
	}
	"HudAmmo"
	{
		"xpos" "r150"
	}
}`),
		"resource/ui/extra.res": file(`#base "sub\deeper.res"
"Extra" { "a" "1" }`),
		"resource/ui/sub/deeper.res": file(`"Extra" { "a" "2" "b" "3" }`),
	}

	doc, err := ReadFS(fsys, "resource/ui/hudlayout.res")
	if err != nil {
		t.Fatal(err)
	}
	want := `"Resource/HudLayout.res"{"HudHealth"{"xpos"="10" "ypos"="400"} "HudCustom"{"visible"="1"} "HudAmmo"{"xpos"="r150"}} "Extra"{"a"="1" "b"="3"}`
	if got := dump(doc); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestReadFSSkipsMissingFiles(t *testing.T) {
	fsys := fstest.MapFS{
		"a.res": file(`#base "missing.res"
#include "also_missing.res"
"a" { "k" "v" }`),
	}
	doc, err := ReadFS(fsys, "a.res")
	if err != nil {
		t.Fatal(err)
	}
	if got := dump(doc); got != `"a"{"k"="v"}` {
		t.Errorf("got %s", got)
	}

	if _, err := ReadFS(fsys, "nothing.res"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("reading a missing file: got %v, want fs.ErrNotExist", err)
	}
}

func TestReadFSErrors(t *testing.T) {
	fsys := fstest.MapFS{
		"cycle_a.res":  file(`#include "cycle_b.res"` + "\n" + `"a" {}`),
		"cycle_b.res":  file(`#base "cycle_a.res"` + "\n" + `"b" {}`),
		"self.res":     file(`#include "self.res"`),
		"escape.res":   file(`#base "../../etc/passwd"`),
		"bad.res":      file(`#include "broken.res"`),
		"broken.res":   file(`"a" {`),
		"absolute.res": file(`#include "/etc/passwd"`),
	}
	for name, want := range map[string]string{
		"cycle_a.res":  "include cycle: cycle_a.res -> cycle_b.res -> cycle_a.res",
		"self.res":     "include cycle: self.res -> self.res",
		"escape.res":   "outside the file system",
		"bad.res":      "broken.res: keyvalues: syntax error",
		"absolute.res": "", // joined onto the including file's directory, so simply missing
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ReadFS(fsys, name)
			if want == "" {
				if err != nil {
					t.Errorf("got %v, want the missing include skipped", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("got %v, want an error containing %q", err, want)
			}
		})
	}
	if _, err := ReadFS(fsys, "cycle_a.res"); !errors.Is(err, ErrIncludeCycle) {
		t.Errorf("got %v, want ErrIncludeCycle", err)
	}
}

func TestReadFSIncludeDepthLimit(t *testing.T) {
	fsys := fstest.MapFS{}
	for i := 0; i < 40; i++ {
		fsys[name(i)] = file(`#include "` + name(i+1) + `"`)
	}
	if _, err := ReadFS(fsys, name(0)); err == nil || !strings.Contains(err.Error(), "more than 32 deep") {
		t.Errorf("got %v", err)
	}
}

func name(i int) string { return "f" + strings.Repeat("x", i) + ".res" }

func TestResolve(t *testing.T) {
	doc, err := NewReader(strings.NewReader(`"#BASE" "base"
"Root" { "local" "1" "nested" { "x" "local" } }
"inner" { "#include" "not a directive below the top level" }`)).Read()
	if err != nil {
		t.Fatal(err)
	}
	base, err := NewReader(strings.NewReader(`"OtherName" { "local" "base" "fromBase" "2" "nested" { "x" "base" "y" "base" } }`)).Read()
	if err != nil {
		t.Fatal(err)
	}
	var loaded []string
	resolved, err := Resolve(doc, func(name string) (*KeyValue, error) {
		loaded = append(loaded, name)
		return base, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `"Root"{"local"="1" "nested"{"x"="local" "y"="base"} "fromBase"="2"} "inner"{"#include"="not a directive below the top level"}`
	if got := dump(resolved); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if len(loaded) != 1 || loaded[0] != "base" {
		t.Errorf("loaded %q", loaded)
	}

	// The inputs are unchanged, and the result shares no nodes with them
	if !strings.Contains(dump(doc), `"#BASE"`) || strings.Contains(dump(base), "Root") {
		t.Error("Resolve modified its inputs")
	}
	if err := find(t, resolved, "Root", "nested", "y").SetValue("changed"); err != nil {
		t.Fatal(err)
	}
	if got := asString(t, find(t, base, "OtherName", "nested", "y")); got != "base" {
		t.Error("the result shares nodes with the base document")
	}

	// A base without a block merges into the top level
	leafBase, _ := NewReader(strings.NewReader(`"extra" "1"`)).Read()
	resolved, err = Resolve(doc, func(string) (*KeyValue, error) { return leafBase, nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resolved.Find("extra"); err != nil {
		t.Errorf("leaf-only base not merged into the top level: %s", dump(resolved))
	}

	loadErr := errors.New("boom")
	if _, err := Resolve(doc, func(string) (*KeyValue, error) { return nil, loadErr }); !errors.Is(err, loadErr) {
		t.Errorf("got %v, want the loader's error", err)
	}
}
