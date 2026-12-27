package keyvalues

import (
	"errors"
	"fmt"
	"strings"
)

// ErrConditional is wrapped by the error Evaluate returns for a conditional it
// cannot parse.
var ErrConditional = errors.New("keyvalues: malformed conditional")

// Conditions are the symbols a conditional can test, such as "$WIN32", mapped to
// whether they are true. Symbols are matched ignoring case, and a symbol that is
// not in the map is false, as in the engine.
type Conditions map[string]bool

// PCConditions returns the symbols the engine defines on a PC running the
// operating system goos, a runtime.GOOS value: $WIN32 (which the engine sets on
// every PC platform, not only Windows), $WINDOWS, $OSX, $LINUX and $POSIX.
// Console symbols such as $X360 and $PS3 are false.
func PCConditions(goos string) Conditions {
	conditions := Conditions{"$WIN32": true}
	switch goos {
	case "windows":
		conditions["$WINDOWS"] = true
	case "darwin":
		conditions["$OSX"] = true
		conditions["$POSIX"] = true
	case "linux":
		conditions["$LINUX"] = true
		conditions["$POSIX"] = true
	}
	return conditions
}

// Evaluate returns a copy of kv without the nodes whose conditional is false, as
// the engine does when it loads a file. Nodes whose conditional is true are kept
// with the conditional removed, so a key may then appear more than once; Find
// returns the first. Neither kv nor its descendants are modified.
//
// A conditional is a symbol such as $X360, optionally negated with !, or an
// expression combining them with && and || and grouped with parentheses, such as
// [$WIN32 && !$OSX]. && binds more tightly than ||.
//
// kv's own conditional is not evaluated: Evaluate applies to its descendants.
func (kv *KeyValue) Evaluate(conditions Conditions) (*KeyValue, error) {
	folded := make(map[string]bool, len(conditions))
	for symbol, value := range conditions {
		folded[strings.ToUpper(symbol)] = value
	}
	out := &KeyValue{key: kv.key, value: kv.value, block: kv.block, condition: kv.condition}
	if err := evaluateChildren(out, kv, folded); err != nil {
		return nil, err
	}
	return out, nil
}

func evaluateChildren(dst, src *KeyValue, conditions map[string]bool) error {
	for _, child := range src.children {
		if child.condition != "" {
			keep, err := evaluateConditional(child.condition, conditions)
			if err != nil {
				return fmt.Errorf("%w [%s] on %q", err, child.condition, child.key)
			}
			if !keep {
				continue
			}
		}
		c := &KeyValue{key: child.key, value: child.value, block: child.block}
		if err := evaluateChildren(c, child, conditions); err != nil {
			return err
		}
		dst.appendChild(c)
	}
	return nil
}

// evaluateConditional evaluates the text of a conditional, without its brackets
func evaluateConditional(text string, conditions map[string]bool) (bool, error) {
	p := conditionalParser{text: text, conditions: conditions}
	value, err := p.or()
	if err != nil {
		return false, err
	}
	if p.skipSpace(); p.pos < len(p.text) {
		return false, fmt.Errorf("%w: unexpected %q", ErrConditional, p.text[p.pos:])
	}
	return value, nil
}

// conditionalParser is a recursive descent parser for conditionals:
//
//	or    = and { "||" and }
//	and   = unary { "&&" unary }
//	unary = "!" unary | "(" or ")" | symbol
type conditionalParser struct {
	text       string
	pos        int
	depth      int
	conditions map[string]bool
}

// maxConditionalDepth limits nesting so malformed input cannot exhaust the stack
const maxConditionalDepth = 32

func (p *conditionalParser) skipSpace() {
	for p.pos < len(p.text) && (p.text[p.pos] == ' ' || p.text[p.pos] == '\t') {
		p.pos++
	}
}

func (p *conditionalParser) consume(op string) bool {
	p.skipSpace()
	if strings.HasPrefix(p.text[p.pos:], op) {
		p.pos += len(op)
		return true
	}
	return false
}

func (p *conditionalParser) or() (bool, error) {
	value, err := p.and()
	for err == nil && p.consume("||") {
		var rhs bool
		rhs, err = p.and()
		value = value || rhs
	}
	return value, err
}

func (p *conditionalParser) and() (bool, error) {
	value, err := p.unary()
	for err == nil && p.consume("&&") {
		var rhs bool
		rhs, err = p.unary()
		value = value && rhs
	}
	return value, err
}

func (p *conditionalParser) unary() (bool, error) {
	if p.depth++; p.depth > maxConditionalDepth {
		return false, fmt.Errorf("%w: nested more than %d deep", ErrConditional, maxConditionalDepth)
	}
	defer func() { p.depth-- }()

	switch {
	case p.consume("!"):
		value, err := p.unary()
		return !value, err
	case p.consume("("):
		value, err := p.or()
		if err == nil && !p.consume(")") {
			err = fmt.Errorf("%w: missing ')'", ErrConditional)
		}
		return value, err
	}

	p.skipSpace()
	start := p.pos
	for p.pos < len(p.text) && strings.IndexByte(" \t!()&|", p.text[p.pos]) < 0 {
		p.pos++
	}
	if p.pos == start {
		if p.pos == len(p.text) {
			return false, fmt.Errorf("%w: expected a symbol", ErrConditional)
		}
		return false, fmt.Errorf("%w: unexpected %q", ErrConditional, p.text[p.pos:])
	}
	return p.conditions[strings.ToUpper(p.text[start:p.pos])], nil
}
