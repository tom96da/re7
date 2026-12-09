// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package parse

import (
	"strings"

	"github.com/tom96da/re7/internal/ast"
)

const outsideClass, inClass = 0, 1

func (p *parser) class() (*ast.Node, error) {
	negate := p.eatByte('^')
	var ranges []ast.Range
	for opening := true; !p.eatClose(opening); opening = false {
		if p.pos >= len(p.src) {
			return nil, p.Fail("missing ']'")
		}
		first, err := p.classMember()
		if err != nil {
			return nil, err
		}
		if ranges, err = p.classRange(ranges, first); err != nil {
			return nil, err
		}
	}
	return &ast.Node{Kind: ast.KindClass, Ranges: ranges, Negate: negate}, nil
}

// eatClose steps over the ] that ends a class, which one that opens it may not be.
func (p *parser) eatClose(opening bool) bool {
	return (!opening || !p.syntax.LeadingBracket) && p.eatByte(']')
}

// classMember reads what may start a range, which a named class is not the end of.
func (p *parser) classMember() (classItem, error) {
	if p.syntax.NamedClass == nil || !strings.HasPrefix(p.src[p.pos:], "[:") {
		return p.classAtom()
	}
	name, _, closed := strings.Cut(p.src[p.pos+len("[:"):], ":]")
	if !closed {
		return p.classAtom()
	}
	class, known := p.syntax.NamedClass(name)
	if !known {
		return classItem{}, p.Fail("invalid character class name")
	}
	p.pos += len("[:") + len(name) + len(":]")
	return p.setItem(&class), nil
}

func (p *parser) setItem(escape *Escape) classItem {
	if escape.Negate {
		return classItem{set: Complement(p.setOf(escape)), isSet: true}
	}
	return classItem{set: p.setOf(escape), isSet: true}
}

// classItem is one element of a character class, a code point or the set of an escape.
type classItem struct {
	r     rune
	set   []ast.Range
	isSet bool
}

// Avoids allocating a list for each character of a class.
func (it classItem) appendTo(ranges []ast.Range) []ast.Range {
	if it.isSet {
		return append(ranges, it.set...)
	}
	return append(ranges, ast.Range{Lo: it.r, Hi: it.r})
}

// classRange appends what first stands for, reading the end of the range if first starts one.
func (p *parser) classRange(ranges []ast.Range, first classItem) ([]ast.Range, error) {
	if p.pos+1 >= len(p.src) || p.src[p.pos] != '-' || p.src[p.pos+1] == ']' ||
		first.isSet && p.syntax.CharacterRanges {
		return first.appendTo(ranges), nil
	}
	p.pos++
	last, err := p.classAtom()
	if err != nil {
		return nil, err
	}
	if first.isSet || last.isSet {
		if p.syntax.Strict || p.syntax.CharacterRanges {
			return nil, p.Fail("class escape in a range")
		}
		return last.appendTo(append(first.appendTo(ranges), ast.Range{Lo: '-', Hi: '-'})), nil
	}
	if first.r > last.r {
		return nil, p.Fail("range out of order in character class")
	}
	return append(ranges, ast.Range{Lo: first.r, Hi: last.r}), nil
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
		return p.setItem(escape), nil
	case EscapeRune:
		return classItem{r: escape.Rune}, nil
	case EscapeInvalid:
		return classItem{}, p.Fail(escape.Name)
	case EscapeRead:
		r, err := p.read(escape)
		return classItem{r: r}, err
	case EscapeReadSet:
		set, err := p.readSet(escape)
		if err != nil {
			return classItem{}, err
		}
		return p.setItem(&set), nil
	case EscapeQuote:
		return classItem{}, p.Fail("quotation in a character class")
	case EscapeAssert:
		return classItem{}, p.Fail("assertion in a character class")
	case EscapeReference:
		return classItem{}, p.Fail("reference in a character class")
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
	case EscapeInvalid:
		return nil, p.Fail(escape.Name)
	case EscapeRead:
		r, err := p.read(escape)
		if err != nil {
			return nil, err
		}
		return &ast.Node{Kind: ast.KindRune, Rune: r}, nil
	case EscapeReadSet:
		set, err := p.readSet(escape)
		if err != nil {
			return nil, err
		}
		if len(set.Strings) > 0 {
			return SetNode(p.setOf(&set), set.Strings, p.options.has(FoldCase)), nil
		}
		return &ast.Node{Kind: ast.KindClass, Ranges: p.setOf(&set), Negate: set.Negate}, nil
	case EscapeQuote:
		return p.quote(escape.Name), nil
	case EscapeReference:
		return p.reference(escape)
	}
	return nil, p.Fail("unknown escape")
}

func (p *parser) read(escape *Escape) (rune, error) {
	cursor := p.lend()
	r, err := escape.Read(cursor)
	p.Cursor = *cursor
	return r, err
}

func (p *parser) setOf(escape *Escape) []ast.Range {
	if escape.FoldSet != nil && p.options.has(FoldCase) {
		return escape.FoldSet
	}
	return escape.Set
}

func (p *parser) readSet(escape *Escape) (Escape, error) {
	cursor := p.lend()
	set, err := escape.ReadSet(cursor)
	p.Cursor = *cursor
	return set, err
}

// lookUp returns nil for a character that stands for itself.
func (p *parser) lookUp(inClass int) (*Escape, error) {
	if p.pos >= len(p.src) {
		return nil, p.Fail(`\ at end of pattern`)
	}
	escape := p.syntax.escapes[inClass][p.src[p.pos]]
	// A rejected escape is not stepped over, so that the error points at it.
	if escape != nil && escape.Kind != EscapeInvalid {
		p.pos++
	}
	return escape, nil
}
