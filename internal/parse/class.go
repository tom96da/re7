// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package parse

import (
	"cmp"
	"slices"
	"unicode"

	"github.com/tom96da/re7/internal/ast"
)

const outsideClass, inClass = 0, 1

func (p *parser) class() (*ast.Node, error) {
	negate := p.eatByte('^')
	var ranges []ast.Range
	for !p.eatByte(']') {
		if p.pos >= len(p.src) {
			return nil, p.Fail("missing ']'")
		}
		first, err := p.classAtom()
		if err != nil {
			return nil, err
		}
		added, err := p.classRange(first)
		if err != nil {
			return nil, err
		}
		ranges = append(ranges, added...)
	}
	return &ast.Node{Kind: ast.KindClass, Ranges: ranges, Negate: negate}, nil
}

// classItem is one element of a character class, a code point or the set of an escape.
type classItem struct {
	r     rune
	set   []ast.Range
	isSet bool
}

func (it classItem) ranges() []ast.Range {
	if it.isSet {
		return it.set
	}
	return []ast.Range{{Lo: it.r, Hi: it.r}}
}

func (p *parser) classRange(first classItem) ([]ast.Range, error) {
	if p.pos+1 >= len(p.src) || p.src[p.pos] != '-' || p.src[p.pos+1] == ']' {
		return first.ranges(), nil
	}
	p.pos++
	last, err := p.classAtom()
	if err != nil {
		return nil, err
	}
	if first.isSet || last.isSet {
		if p.syntax.Strict {
			return nil, p.Fail("class escape in a range")
		}
		out := append(slices.Clone(first.ranges()), ast.Range{Lo: '-', Hi: '-'})
		return append(out, last.ranges()...), nil
	}
	if first.r > last.r {
		return nil, p.Fail("range out of order in character class")
	}
	return []ast.Range{{Lo: first.r, Hi: last.r}}, nil
}

func (p *parser) classAtom() (classItem, error) {
	if !p.eatByte('\\') {
		return classItem{r: p.Rune()}, nil
	}
	escape, err := p.lookUp(inClass)
	if err != nil {
		return classItem{}, err
	}
	if escape == nil {
		return classItem{r: p.Rune()}, nil
	}
	switch escape.Kind {
	case EscapeSet:
		if escape.Negate {
			return classItem{set: complement(p.setOf(escape)), isSet: true}, nil
		}
		return classItem{set: p.setOf(escape), isSet: true}, nil
	case EscapeRune:
		return classItem{r: escape.Rune}, nil
	case EscapeUnsupported:
		return classItem{}, p.Unsupported(escape.Name)
	case EscapeInvalid:
		return classItem{}, p.Fail(escape.Name)
	case EscapeRead:
		r, err := p.read(escape)
		return classItem{r: r}, err
	case EscapeAssert:
		return classItem{}, p.Fail("assertion in a character class")
	}
	return classItem{}, p.Fail("unknown escape")
}

func (p *parser) escape() (*ast.Node, error) {
	escape, err := p.lookUp(outsideClass)
	if err != nil {
		return nil, err
	}
	if escape == nil {
		return &ast.Node{Kind: ast.KindRune, Rune: p.Rune()}, nil
	}
	switch escape.Kind {
	case EscapeSet:
		// The nodes share the ranges, which nothing changes.
		return &ast.Node{Kind: ast.KindClass, Ranges: p.setOf(escape), Negate: escape.Negate}, nil
	case EscapeAssert:
		return &ast.Node{Kind: ast.KindAssert, Assert: escape.Assert}, nil
	case EscapeRune:
		return &ast.Node{Kind: ast.KindRune, Rune: escape.Rune}, nil
	case EscapeUnsupported:
		return nil, p.Unsupported(escape.Name)
	case EscapeInvalid:
		return nil, p.Fail(escape.Name)
	case EscapeRead:
		r, err := p.read(escape)
		if err != nil {
			return nil, err
		}
		return &ast.Node{Kind: ast.KindRune, Rune: r}, nil
	}
	return nil, p.Fail("unknown escape")
}

func (p *parser) read(escape *Escape) (rune, error) {
	// Not &p.Cursor, which would move the whole parser to the heap for every pattern.
	cursor := p.Cursor
	r, err := escape.Read(&cursor)
	p.Cursor = cursor
	return r, err
}

func (p *parser) setOf(escape *Escape) []ast.Range {
	if escape.FoldSet != nil && p.options.has(FoldCase) {
		return escape.FoldSet
	}
	return escape.Set
}

// lookUp returns nil for a character that stands for itself.
func (p *parser) lookUp(inClass int) (*Escape, error) {
	if p.pos >= len(p.src) {
		return nil, p.Fail(`\ at end of pattern`)
	}
	escape := p.syntax.escapes[inClass][p.src[p.pos]]
	// A rejected escape is not stepped over, so that the error points at it.
	if escape != nil && escape.Kind != EscapeUnsupported && escape.Kind != EscapeInvalid {
		p.pos++
	}
	return escape, nil
}

func complement(ranges []ast.Range) []ast.Range {
	sorted := slices.Clone(ranges)
	slices.SortFunc(sorted, func(a, b ast.Range) int { return cmp.Compare(a.Lo, b.Lo) })
	var out []ast.Range
	var start rune
	for _, r := range sorted {
		if r.Lo > start {
			out = append(out, ast.Range{Lo: start, Hi: r.Lo - 1})
		}
		start = max(start, r.Hi+1)
	}
	if start <= unicode.MaxRune {
		out = append(out, ast.Range{Lo: start, Hi: unicode.MaxRune})
	}
	return out
}
