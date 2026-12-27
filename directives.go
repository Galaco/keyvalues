package keyvalues

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// The directives the engine resolves at the top level of a file
const (
	directiveInclude = "#include"
	directiveBase    = "#base"
)

// ErrIncludeCycle is wrapped by the error ReadFS returns when files include
// each other, directly or indirectly.
var ErrIncludeCycle = errors.New("keyvalues: include cycle")

// maxIncludeDepth limits how deeply files may include one another
const maxIncludeDepth = 32

// Resolve returns a copy of doc, a document root as Read returns it, with its
// top-level #include and #base directives applied as the engine applies them:
//
//   - The top-level nodes of each #include file are appended after doc's, in
//     the order the directives appear.
//   - Each #base file then fills in what doc lacks: its first top-level block is
//     merged into doc's first top-level block, whatever their keys, keeping
//     doc's values and merging blocks found in both recursively. A #base file
//     with no block is merged into doc's top level.
//
// The directives themselves are removed. load is called with each directive's
// value and returns that file's document, which should have its own directives
// resolved already. If load returns a nil document and no error, the directive
// is skipped, as the engine skips files it cannot find. ReadFS does all of this
// for files in an fs.FS.
//
// Directives anywhere but the top level are ordinary keys, as in the engine.
// Neither doc nor the documents load returns are modified.
func Resolve(doc *KeyValue, load func(name string) (*KeyValue, error)) (*KeyValue, error) {
	out := &KeyValue{key: doc.key, value: doc.value, block: doc.block, condition: doc.condition}
	var includes, bases []string
	for _, child := range doc.children {
		if !child.block {
			switch {
			case strings.EqualFold(child.key, directiveInclude):
				includes = append(includes, child.value)
				continue
			case strings.EqualFold(child.key, directiveBase):
				bases = append(bases, child.value)
				continue
			}
		}
		out.appendChild(child.clone())
	}

	for _, name := range includes {
		included, err := load(name)
		if err != nil {
			return nil, fmt.Errorf("keyvalues: #include %q: %w", name, err)
		}
		if included == nil {
			continue
		}
		for _, child := range included.children {
			out.appendChild(child.clone())
		}
	}
	for _, name := range bases {
		base, err := load(name)
		if err != nil {
			return nil, fmt.Errorf("keyvalues: #base %q: %w", name, err)
		}
		if base == nil {
			continue
		}
		dst, src := firstBlock(out), firstBlock(base)
		if dst == nil || src == nil {
			dst, src = out, base
		}
		mergeInto(dst, src.clone(), false)
	}
	return out, nil
}

func firstBlock(doc *KeyValue) *KeyValue {
	for _, child := range doc.children {
		if child.block {
			return child
		}
	}
	return nil
}

// ReadFS reads the file name from fsys and resolves its #include and #base
// directives, and those of the files they name, as Resolve describes. A
// directive's path is relative to the directory of the file it appears in, and
// may use \ or / as a separator. A directive naming a file that does not exist
// is skipped, as in the engine, but the file name itself must exist. Files are
// read with NewReader's defaults; use Resolve with your own loader for other
// settings.
func ReadFS(fsys fs.FS, name string) (*KeyValue, error) {
	return readFS(fsys, name, nil)
}

func readFS(fsys fs.FS, name string, stack []string) (*KeyValue, error) {
	for _, open := range stack {
		if open == name {
			return nil, fmt.Errorf("%w: %s", ErrIncludeCycle, strings.Join(append(stack, name), " -> "))
		}
	}
	if len(stack) >= maxIncludeDepth {
		return nil, fmt.Errorf("keyvalues: files include each other more than %d deep", maxIncludeDepth)
	}

	file, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	doc, err := NewReader(file).Read()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	stack = append(stack, name)
	dir := path.Dir(name)
	return Resolve(doc, func(target string) (*KeyValue, error) {
		target = path.Join(dir, strings.ReplaceAll(target, `\`, "/"))
		if !fs.ValidPath(target) {
			return nil, fmt.Errorf("keyvalues: %q is outside the file system", target)
		}
		doc, err := readFS(fsys, target, stack)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return doc, err
	})
}
