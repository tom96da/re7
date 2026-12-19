// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package compile

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/engine"
)

// setPrefix lets a search jump to where a match can start.
func setPrefix(code *engine.Code, tree *ast.Tree, rules *ast.Rules) {
	var prefix strings.Builder
	whole := leading(tree.Root, &prefix, rules)
	code.Literal = whole
	if prefix.Len() == 0 {
		return
	}
	code.Prefix = prefix.String()
	code.Whole = whole && tree.NumGroups == 0
}

// leading writes what every match of n starts with, and reports whether that is all of n.
func leading(n *ast.Node, prefix *strings.Builder, rules *ast.Rules) bool {
	switch n.Kind { //nolint:exhaustive // what does not start with a character stops the prefix
	case ast.KindEmpty:
		return true
	case ast.KindRune:
		if !fixed(n, rules) {
			return false
		}
		prefix.WriteRune(n.Rune)
		return true
	case ast.KindConcat:
		return !slices.ContainsFunc(n.Subs, func(sub *ast.Node) bool { return !leading(sub, prefix, rules) })
	case ast.KindClass:
		if len(n.Ranges) != 1 || n.Ranges[0].Lo != n.Ranges[0].Hi || n.Negate {
			return false
		}
		one := ast.Node{Kind: ast.KindRune, Rune: n.Ranges[0].Lo, Fold: n.Fold}
		return leading(&one, prefix, rules)
	case ast.KindGroup:
		return leading(n.Subs[0], prefix, rules)
	case ast.KindRepeat:
		return copies(n, prefix, rules)
	case ast.KindAlt:
		prefix.WriteString(common(n.Subs, rules))
	}
	return false
}

// copies writes the copies of the body that every match of n starts with, and reports whether they are all of n.
func copies(n *ast.Node, prefix *strings.Builder, rules *ast.Rules) bool {
	if n.Hi == 0 {
		return true
	}
	if n.Lo < 1 {
		return false
	}
	start := prefix.Len()
	if !leading(n.Subs[0], prefix, rules) {
		return false
	}
	body := prefix.String()[start:]
	// Keeps a repetition of a high count, which is counted, from making a prefix of many megabytes. Written out, each
	// character of the prefix would be an instruction.
	if body != "" && n.Lo-1 > (maxInsts*utf8.UTFMax-prefix.Len())/len(body) {
		return false
	}
	for range n.Lo - 1 {
		prefix.WriteString(body)
	}
	return n.Lo == n.Hi
}

func common(alts []*ast.Node, rules *ast.Rules) string {
	shared := startOf(alts[0], rules)
	for _, alt := range alts[1:] {
		other := startOf(alt, rules)
		length := 0
		for length < min(len(shared), len(other)) && shared[length] == other[length] {
			length++
		}
		shared = shared[:length]
		if length == 0 {
			break
		}
	}
	// A character cut in the middle is no prefix.
	for shared != "" && !utf8.ValidString(shared) {
		shared = shared[:len(shared)-1]
	}
	return shared
}

func startOf(n *ast.Node, rules *ast.Rules) string {
	var prefix strings.Builder
	leading(n, &prefix, rules)
	return prefix.String()
}

// fixed reports whether n matches exactly one character, in any encoding.
func fixed(n *ast.Node, rules *ast.Rules) bool {
	r := n.Rune
	// U+FFFD also stands for bytes that are no character, and a surrogate is half of one.
	if r == utf8.RuneError || 0xd800 <= r && r <= 0xdfff {
		return false
	}
	if rules.CodeUnits && r > 0xffff {
		return false
	}
	// A case variant could be the other character.
	return !n.Fold || r < utf8.RuneSelf && !unicode.IsLetter(r)
}

// setRequired finds the longest text that every match contains, for a search that has no prefix to look for.
func setRequired(code *engine.Code, tree *ast.Tree, rules *ast.Rules) {
	if code.Prefix != "" {
		return
	}
	var found containing
	found.walk(tree.Root, rules)
	found.flush()
	code.Required = found.best
}

// containing collects text that a match has in one piece.
type containing struct {
	run  []rune
	best string
}

func (c *containing) flush() {
	if text := string(c.run); len(text) > len(c.best) {
		c.best = text
	}
	c.run = c.run[:0]
}

func (c *containing) walk(n *ast.Node, rules *ast.Rules) {
	switch n.Kind { //nolint:exhaustive // what consumes no text leaves the run as it is
	case ast.KindEmpty, ast.KindAssert:
	case ast.KindRune:
		if fixed(n, rules) {
			c.run = append(c.run, n.Rune)
		} else {
			c.flush()
		}
	case ast.KindConcat, ast.KindGroup:
		for _, sub := range n.Subs {
			c.walk(sub, rules)
		}
	case ast.KindRepeat:
		c.flush()
		if n.Lo >= 1 && n.Hi != 0 {
			c.walk(n.Subs[0], rules)
			c.flush()
		}
	default:
		c.flush()
	}
}

// setEndsWithLiteral finds out whether every match of the tree under root ends with the prefix or, where there is
// none, the required text, and whether it is that literal and nothing else besides assertions.
func setEndsWithLiteral(code *engine.Code, root *ast.Node, rules *ast.Rules) {
	literal := code.Prefix
	if literal == "" {
		literal = code.Required
	}
	if literal == "" {
		return
	}
	rest, only := trailing(root, literal, rules)
	code.EndsWithLiteral = rest == ""
	code.EndLiteralOnly = rest == "" && only
}

// trailing takes off the end of literal the characters that every match of n ends with, and returns what is left of
// it. It reports whether all of n is those characters and assertions.
func trailing(n *ast.Node, literal string, rules *ast.Rules) (string, bool) {
	switch n.Kind { //nolint:exhaustive // what is not a character or an assertion stops the literal
	case ast.KindEmpty, ast.KindAssert:
		return literal, true
	case ast.KindRune:
		last, size := utf8.DecodeLastRuneInString(literal)
		if literal == "" || last != n.Rune || !fixed(n, rules) {
			return literal, false
		}
		return literal[:len(literal)-size], true
	case ast.KindConcat:
		for _, sub := range slices.Backward(n.Subs) {
			// Avoids a call for each character of the literal where it is ASCII and does not ignore case, as most are,
			// which is always fixed.
			if sub.Kind == ast.KindRune && !sub.Fold && sub.Rune < utf8.RuneSelf && literal != "" &&
				rune(literal[len(literal)-1]) == sub.Rune {
				literal = literal[:len(literal)-1]
				continue
			}
			var all bool
			if literal, all = trailing(sub, literal, rules); !all {
				return literal, false
			}
		}
		return literal, true
	case ast.KindGroup:
		return trailing(n.Subs[0], literal, rules)
	}
	return literal, false
}
