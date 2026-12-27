package keyvalues

import (
	"errors"
	"strings"
	"testing"
)

func TestEvaluateConditionals(t *testing.T) {
	const material = `"LightmappedGeneric"
{
	"$basetexture" "concrete/floor"
	"$envmap" "env_cubemap" [!$X360]
	"$envmap" "concrete/xbox_cube" [$X360]
	"$bumpmap" "concrete/floor_normal" [$WIN32&&!$OSX]
	"$detail" "detail/noise" [$OSX||$LINUX]
	"360only" [$X360]
	{
		"$nocull" "1"
	}
	"Proxies"
	{
		"Sine" [$POSIX]
		{
			"sineperiod" "2"
		}
	}
}`
	doc, err := NewReader(strings.NewReader(material)).Read()
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name       string
		conditions Conditions
		want       string
	}{
		{"windows", PCConditions("windows"),
			`"LightmappedGeneric"{"$basetexture"="concrete/floor" "$envmap"="env_cubemap" "$bumpmap"="concrete/floor_normal" "Proxies"{}}`},
		{"linux", PCConditions("linux"),
			`"LightmappedGeneric"{"$basetexture"="concrete/floor" "$envmap"="env_cubemap" "$bumpmap"="concrete/floor_normal" "$detail"="detail/noise" "Proxies"{"Sine"{"sineperiod"="2"}}}`},
		{"mac", PCConditions("darwin"),
			`"LightmappedGeneric"{"$basetexture"="concrete/floor" "$envmap"="env_cubemap" "$detail"="detail/noise" "Proxies"{"Sine"{"sineperiod"="2"}}}`},
		{"xbox, lower case symbol", Conditions{"$x360": true},
			`"LightmappedGeneric"{"$basetexture"="concrete/floor" "$envmap"="concrete/xbox_cube" "360only"{"$nocull"="1"} "Proxies"{}}`},
		{"nothing defined", nil,
			`"LightmappedGeneric"{"$basetexture"="concrete/floor" "$envmap"="env_cubemap" "Proxies"{}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := doc.Evaluate(tc.conditions)
			if err != nil {
				t.Fatal(err)
			}
			if s := dump(got); s != tc.want {
				t.Errorf("got  %s\nwant %s", s, tc.want)
			}
			for _, n := range walk(got) {
				if n.Condition() != "" {
					t.Errorf("%q kept its conditional %q", n.Key(), n.Condition())
				}
			}
		})
	}

	// The source document is unchanged
	if !strings.Contains(dump(doc), `"360only"`) {
		t.Error("Evaluate modified its receiver")
	}
	envmaps := find(t, doc, "LightmappedGeneric").FindAll("$envmap")
	if len(envmaps) != 2 || envmaps[1].Condition() != "$X360" {
		t.Error("Evaluate modified the source nodes")
	}
}

func walk(kv *KeyValue) []*KeyValue {
	nodes := []*KeyValue{kv}
	for _, c := range kv.children {
		nodes = append(nodes, walk(c)...)
	}
	return nodes
}

func TestEvaluateConditionalExpressions(t *testing.T) {
	conditions := map[string]bool{"$A": true, "$B": false, "$C": true}
	for text, want := range map[string]bool{
		"$A":                true,
		"$B":                false,
		"$UNDEFINED":        false,
		"!$B":               true,
		"!!$A":              true,
		"$A && $B":          false,
		"$A||$B":            true,
		"$B || $A && $C":    true,
		"$B || $A && !$C":   false,
		"($B || $A) && $C":  true,
		"!($A && $C)":       false,
		"  $A  ":            true,
		"$a":                true,
		"$A && ($B || !$B)": true,
	} {
		got, err := evaluateConditional(text, conditions)
		if err != nil {
			t.Errorf("[%s]: %v", text, err)
		} else if got != want {
			t.Errorf("[%s] = %v, want %v", text, got, want)
		}
	}

	for _, text := range []string{"", "!", "$A &&", "&& $A", "($A", "$A)", "$A $B", "$A & $B", strings.Repeat("(", 100) + "$A" + strings.Repeat(")", 100)} {
		if _, err := evaluateConditional(text, conditions); !errors.Is(err, ErrConditional) {
			t.Errorf("[%s]: got %v, want ErrConditional", text, err)
		}
	}
}

func TestEvaluateReportsMalformedConditional(t *testing.T) {
	doc, err := NewReader(strings.NewReader(`"a" { "b" "c" [$X360&&] }`)).Read()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := doc.Evaluate(nil); !errors.Is(err, ErrConditional) || !strings.Contains(err.Error(), `"b"`) {
		t.Errorf("got %v, want ErrConditional naming key b", err)
	}
}

func TestPCConditions(t *testing.T) {
	for goos, want := range map[string][]string{
		"windows": {"$WIN32", "$WINDOWS"},
		"darwin":  {"$WIN32", "$OSX", "$POSIX"},
		"linux":   {"$WIN32", "$LINUX", "$POSIX"},
		"plan9":   {"$WIN32"},
	} {
		got := PCConditions(goos)
		if len(got) != len(want) {
			t.Errorf("%s: %v, want %v", goos, got, want)
		}
		for _, symbol := range want {
			if !got[symbol] {
				t.Errorf("%s: %s not set", goos, symbol)
			}
		}
	}
}
