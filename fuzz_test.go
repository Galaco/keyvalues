package keyvalues

import (
	"encoding/binary"
	"errors"
	"strings"
	"testing"
)

// FuzzRead checks that any input either parses into a well formed tree, no
// deeper than DefaultMaxDepth, that survives being written as UTF-8 and UTF-16
// and read back unchanged, or fails with a *SyntaxError.
func FuzzRead(f *testing.F) {
	for _, tc := range readCases {
		f.Add(tc.input)
		f.Add(string(encodeUTF16(tc.input, binary.LittleEndian)))
		f.Add(string(encodeUTF16(tc.input, binary.BigEndian)))
	}
	for _, tc := range readErrorCases {
		f.Add(tc.input)
		f.Add(string(encodeUTF16(tc.input, binary.LittleEndian)))
	}
	for _, data := range fixtures(f) {
		f.Add(data)
	}
	f.Add(nested(DefaultMaxDepth))
	f.Add(nested(DefaultMaxDepth + 1))

	f.Fuzz(func(t *testing.T, input string) {
		for _, escapes := range []bool{false, true} {
			r := NewReader(strings.NewReader(input))
			if escapes {
				r.UseEscapeSequences()
			}
			doc, err := r.Read()
			if err != nil {
				var syntaxErr *SyntaxError
				if !errors.As(err, &syntaxErr) {
					t.Fatalf("escapes %v: got %T %v, want a *SyntaxError", escapes, err, err)
				}
				continue
			}
			checkParents(t, doc)
			if d := depth(doc); d > DefaultMaxDepth {
				t.Fatalf("escapes %v: tree is %d blocks deep, want at most %d", escapes, d, DefaultMaxDepth)
			}
			if err := roundTrip(input, escapes); err != nil {
				t.Fatalf("escapes %v: %v", escapes, err)
			}
		}
	})
}

// depth returns how deeply blocks nest below kv.
func depth(kv *KeyValue) int {
	deepest := 0
	for _, child := range kv.children {
		if child.block {
			if d := 1 + depth(child); d > deepest {
				deepest = d
			}
		}
	}
	return deepest
}

// FuzzEvaluateConditional checks that any conditional either evaluates or
// returns ErrConditional, without panicking.
func FuzzEvaluateConditional(f *testing.F) {
	for _, seed := range []string{"$X360", "!$WIN32", "$WIN32&&!$OSX", "($A||$B)&&!$C", "((", "&&"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		_, err := evaluateConditional(text, map[string]bool{"$WIN32": true, "$A": true})
		if err != nil && !errors.Is(err, ErrConditional) {
			t.Fatalf("[%s]: unexpected error %v", text, err)
		}
	})
}
