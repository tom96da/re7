// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package parse

import (
	"cmp"
	"slices"
	"unicode"
	"unicode/utf8"

	"github.com/tom96da/re7/internal/ast"
)

// Property is what names a set of characters in braces, such as {Greek} or {Script=Greek}.
type Property struct {
	Name, Value string
	HasValue    bool
}

// Property reads one from the opening brace to the closing one.
func (c *Cursor) Property() (Property, bool) {
	var p Property
	if !c.Eat("{") {
		return p, false
	}
	p.Name = c.word()
	if c.Eat("=") {
		p.HasValue, p.Value = true, c.word()
	}
	return p, p.Name != "" && (!p.HasValue || p.Value != "") && c.Eat("}")
}

func (c *Cursor) word() string {
	start := c.pos
	for c.pos < len(c.src) && isWordByte(c.src[c.pos]) {
		c.pos++
	}
	return c.src[start:c.pos]
}

func isWordByte(b byte) bool {
	return b == '_' || '0' <= b && b <= '9' || 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z'
}

// FromTable returns the ranges of a table of Go's unicode package.
func FromTable(table *unicode.RangeTable) []ast.Range {
	var out []ast.Range
	add := func(low, high, stride rune) {
		if stride == 1 {
			out = append(out, ast.Range{Lo: low, Hi: high})
			return
		}
		for r := low; r <= high; r += stride {
			out = append(out, ast.Range{Lo: r, Hi: r})
		}
	}
	for _, r := range table.R16 {
		add(rune(r.Lo), rune(r.Hi), rune(r.Stride))
	}
	for _, r := range table.R32 {
		add(rune(r.Lo), rune(r.Hi), rune(r.Stride)) //nolint:gosec // a table holds code points
	}
	return out
}

// Union returns the ranges of all the sets, in order and without overlap.
func Union(sets ...[]ast.Range) []ast.Range {
	all := slices.Concat(sets...)
	slices.SortFunc(all, func(a, b ast.Range) int { return cmp.Compare(a.Lo, b.Lo) })
	out := all[:0]
	for _, r := range all {
		if n := len(out); n > 0 && r.Lo <= out[n-1].Hi+1 {
			out[n-1].Hi = max(out[n-1].Hi, r.Hi)
			continue
		}
		out = append(out, r)
	}
	return out
}

// Complement returns every code point that is in none of the ranges.
func Complement(ranges []ast.Range) []ast.Range {
	var out []ast.Range
	var start rune
	for _, r := range Union(ranges) {
		if r.Lo > start {
			out = append(out, ast.Range{Lo: start, Hi: r.Lo - 1})
		}
		start = r.Hi + 1
	}
	if start <= unicode.MaxRune {
		out = append(out, ast.Range{Lo: start, Hi: unicode.MaxRune})
	}
	return out
}

// SetNode is a set of characters and strings as a tree: the longer strings first, then the characters, then the
// empty string.
func SetNode(ranges []ast.Range, strs []string, fold bool) *ast.Node {
	var alts []*ast.Node
	strs = slices.Clone(strs)
	slices.SortStableFunc(strs, func(x, y string) int { return utf8.RuneCountInString(y) - utf8.RuneCountInString(x) })
	empty := false
	for _, s := range strs {
		if s == "" {
			empty = true
			continue
		}
		var items []*ast.Node
		for _, r := range s {
			items = append(items, &ast.Node{Kind: ast.KindRune, Rune: r, Fold: fold})
		}
		alts = append(alts, &ast.Node{Kind: ast.KindConcat, Subs: items})
	}
	if len(alts) == 0 && !empty {
		return &ast.Node{Kind: ast.KindClass, Ranges: ranges}
	}
	if len(ranges) > 0 {
		alts = append(alts, &ast.Node{Kind: ast.KindClass, Ranges: ranges})
	}
	if empty {
		alts = append(alts, &ast.Node{Kind: ast.KindEmpty})
	}
	if len(alts) == 1 && alts[0].Kind == ast.KindEmpty {
		// A quantifier can follow only a node that is not empty.
		return &ast.Node{Kind: ast.KindConcat, Subs: alts}
	}
	if len(alts) == 1 {
		return alts[0]
	}
	return &ast.Node{Kind: ast.KindAlt, Subs: alts}
}
