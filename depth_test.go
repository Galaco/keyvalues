package keyvalues

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// nested returns depth blocks nested in one another, each named "k", with a
// leaf in the innermost.
func nested(depth int) string {
	return strings.Repeat("k{", depth) + `leaf value` + strings.Repeat("}", depth)
}

func readDepth(input string, maxDepth *int) (*KeyValue, error) {
	r := NewReader(strings.NewReader(input))
	if maxDepth != nil {
		r.SetMaxDepth(*maxDepth)
	}
	return r.Read()
}

func intPtr(n int) *int { return &n }

func TestRead_MaxDepth(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		maxDepth *int // nil leaves the default
		wantErr  *SyntaxError
	}{
		{"default limit", nested(DefaultMaxDepth), nil, nil},
		{"past default limit", nested(DefaultMaxDepth + 1), nil,
			&SyntaxError{Line: 1, Column: 2*DefaultMaxDepth + 1, Msg: `block "k" is nested more than 256 deep`}},
		{"custom limit", nested(3), intPtr(3), nil},
		{"past custom limit", "a {\n b {\n  c {\n   d { }\n  }\n }\n}", intPtr(3),
			&SyntaxError{Line: 4, Column: 4, Msg: `block "d" is nested more than 3 deep`}},
		{"limit of 1", `a { b c } d { e f }`, intPtr(1), nil},
		{"past limit of 1", `a { b { } }`, intPtr(1),
			&SyntaxError{Line: 1, Column: 5, Msg: `block "b" is nested more than 1 deep`}},
		{"leaves do not count", `a { b c }`, intPtr(1), nil},
		{"siblings do not add up", strings.Repeat(nested(2), 100), intPtr(2), nil},
		{"conditional before block", `a { b [$X] { } }`, intPtr(1),
			&SyntaxError{Line: 1, Column: 5, Msg: `block "b" is nested more than 1 deep`}},
		{"no limit", nested(10 * DefaultMaxDepth), intPtr(0), nil},
		{"negative is no limit", nested(10 * DefaultMaxDepth), intPtr(-1), nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := readDepth(tc.input, tc.maxDepth)
			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("Read: %v", err)
				}
				checkParents(t, doc)
				return
			}
			if doc != nil {
				t.Errorf("got a document, want nil")
			}
			var syntaxErr *SyntaxError
			if !errors.As(err, &syntaxErr) {
				t.Fatalf("got error %v, want a *SyntaxError", err)
			}
			if *syntaxErr != *tc.wantErr {
				t.Errorf("got  %+v\nwant %+v", *syntaxErr, *tc.wantErr)
			}
		})
	}
}

// TestRead_DeepNestingRejectedBeforeUse checks that input nested far past the
// limit, which would make Patch, Replace and Write recurse once per level,
// is rejected rather than read.
func TestRead_DeepNestingRejectedBeforeUse(t *testing.T) {
	_, err := readDepth(nested(1_000_000), nil)
	var syntaxErr *SyntaxError
	if !errors.As(err, &syntaxErr) {
		t.Fatalf("got error %v, want a *SyntaxError", err)
	}
}

// TestMaxDepthTreeIsUsable checks that a tree at the default limit can be
// patched, replaced, written and read back.
func TestMaxDepthTreeIsUsable(t *testing.T) {
	doc, err := readDepth(nested(DefaultMaxDepth), nil)
	if err != nil {
		t.Fatal(err)
	}
	root, err := doc.Find("k")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := root.Patch(root); err != nil {
		t.Fatalf("Patch: %v", err)
	}
	if _, err := root.Replace(root); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	var buf bytes.Buffer
	if err := NewWriter(&buf).Write(doc); err != nil {
		t.Fatalf("Write: %v", err)
	}
	again, err := readDepth(buf.String(), nil)
	if err != nil {
		t.Fatalf("reading written output: %v", err)
	}
	if dump(again) != dump(doc) {
		t.Errorf("tree changed after writing and reading back")
	}
}
