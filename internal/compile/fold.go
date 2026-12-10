// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package compile

import (
	"slices"
	"sort"
	"unicode"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/engine"
)

// eachVariant returns the count of simple case variants of r, and yields those that match it.
func eachVariant(r rune, canonicalize func(rune) rune, yield func(rune)) int {
	total := 0
	f := unicode.SimpleFold(r)
	if f == r {
		return 0
	}
	want := canonicalize(r)
	for ; f != r; f = unicode.SimpleFold(f) {
		total++
		if canonicalize(f) == want {
			yield(f)
		}
	}
	return total
}

// Not new instructions, which slowed matching that never ignores case.
func (c *compiler) character(n *ast.Node) {
	switch {
	case !n.Fold:
		c.emit(engine.Inst{Op: engine.OpRune, Rune: n.Rune})
	case c.rules.Canonicalize == nil:
		c.emit(engine.Inst{Op: engine.OpRuneFold, Rune: n.Rune})
	default:
		c.canonicalCharacter(n.Rune)
	}
}

func (c *compiler) canonicalCharacter(r rune) {
	var matching []rune
	total := eachVariant(r, c.rules.Canonicalize, func(f rune) { matching = append(matching, f) })
	switch len(matching) {
	case 0:
		c.emit(engine.Inst{Op: engine.OpRune, Rune: r})
	case total:
		c.emit(engine.Inst{Op: engine.OpRuneFold, Rune: r})
	default:
		matching = append(matching, r)
		slices.Sort(matching)
		c.set(engine.Set{Ranges: single(matching)})
	}
}

func (c *compiler) class(n *ast.Node) {
	// Avoids a set for each copy of a class in a counted repetition, as each set is prepared.
	if index, ok := c.classes[n]; ok {
		c.emit(engine.Inst{Op: engine.OpClass, Arg: index})
		return
	}
	set := engine.Set{Ranges: n.Ranges, Negate: n.Negate, Fold: n.Fold}
	if n.Fold && c.rules.Canonicalize != nil {
		set.Ranges, set.Fold = c.closedOnce(n), false
	}
	c.set(set)
	// Avoids a map for a pattern that compiles each class once.
	if !c.copied {
		return
	}
	if c.classes == nil {
		c.classes = map[*ast.Node]int{}
	}
	c.classes[n] = len(c.code.Sets) - 1
}

func (c *compiler) set(set engine.Set) {
	c.code.Sets = append(c.code.Sets, set)
	c.emit(engine.Inst{Op: engine.OpClass, Arg: len(c.code.Sets) - 1})
}

// FindIrregular returns the characters whose case partners and matches differ.
func FindIrregular(canonicalize func(rune) rune) *ast.Irregular {
	var apart []rune
	eachCased(func(r rune) {
		if irregular(r, canonicalize) {
			apart = append(apart, r)
		}
	})
	slices.Sort(apart)
	found := &ast.Irregular{}
	for _, r := range slices.Compact(apart) {
		if n := len(found.Apart); n > 0 && found.Apart[n-1].Hi+1 == r {
			found.Apart[n-1].Hi = r
		} else {
			found.Apart = append(found.Apart, ast.Range{Lo: r, Hi: r})
		}
		var variants []rune
		eachVariant(r, canonicalize, func(variant rune) { variants = append(variants, variant) })
		if len(variants) > 0 {
			found.Linked = append(found.Linked, ast.Linked{Rune: r, Variants: variants})
		}
	}
	return found
}

func irregular(r rune, canonicalize func(rune) rune) bool {
	next := unicode.SimpleFold(r)
	paired := next != r && unicode.SimpleFold(next) == r && canonicalize(next) == canonicalize(r)
	upper, lower, title := unicode.ToUpper(r), unicode.ToLower(r), unicode.ToTitle(r)
	for _, partner := range [...]rune{upper, lower, title} {
		if partner != r && (!paired || partner != next) {
			return true
		}
	}
	return next != r && (!paired || next != upper && next != lower)
}

// closedOnce keeps the result for a node, which a counted repetition compiles once for each copy.
func (c *compiler) closedOnce(n *ast.Node) []ast.Range {
	if known, ok := c.closures[n]; ok {
		return known
	}
	if c.closures == nil {
		c.closures = map[*ast.Node][]ast.Range{}
	}
	c.closures[n] = c.closed(n.Ranges)
	return c.closures[n]
}

// Not a member at a time, which showed in the compile time of a class.
func (c *compiler) closed(ranges []ast.Range) []ast.Range {
	found := c.rules.Irregular()
	out := slices.Clone(ranges)
	addPartners := func(partners ast.Range) {
		eachOutside(partners, found.Apart, func(r ast.Range) { out = append(out, r) })
	}
	for _, r := range ranges {
		eachOutside(r, found.Apart, func(regular ast.Range) { eachPartner(regular, addPartners) })
		// Not every linked character asked whether it is a member, which showed in the compile time.
		first := sort.Search(len(found.Linked), func(i int) bool { return found.Linked[i].Rune >= r.Lo })
		for _, link := range found.Linked[first:] {
			if link.Rune > r.Hi {
				break
			}
			for _, variant := range link.Variants {
				out = append(out, ast.Range{Lo: variant, Hi: variant})
			}
		}
	}
	return out
}

// eachPartner calls yield with the case partners of the code points of r, as unicode.CaseRanges has them.
func eachPartner(r ast.Range, yield func(ast.Range)) {
	// Not slices.BinarySearchFunc, whose copy of each entry showed in the compile time.
	first := sort.Search(len(unicode.CaseRanges), func(i int) bool {
		return rune(unicode.CaseRanges[i].Hi) >= r.Lo //nolint:gosec // a table holds code points
	})
	for i := first; i < len(unicode.CaseRanges); i++ {
		cases := &unicode.CaseRanges[i]
		start, end := rune(cases.Lo), rune(cases.Hi) //nolint:gosec // a table holds code points
		if start > r.Hi {
			return
		}
		low, high := max(r.Lo, start), min(r.Hi, end)
		for _, delta := range cases.Delta {
			switch delta {
			case 0:
			case unicode.UpperLower:
				// Upper and lower case alternate, so the partners are within the pairs the range touches.
				yield(ast.Range{Lo: low - (low-start)%alternation, Hi: high + 1 - (high-start)%alternation})
			default:
				yield(ast.Range{Lo: low + delta, Hi: high + delta})
			}
		}
	}
}

// eachOutside calls yield with the parts of r that are not in excluded, whose ranges are in order and apart.
func eachOutside(r ast.Range, excluded []ast.Range, yield func(ast.Range)) {
	first := sort.Search(len(excluded), func(i int) bool { return excluded[i].Hi >= r.Lo })
	low := r.Lo
	for _, skip := range excluded[first:] {
		if skip.Lo > r.Hi {
			break
		}
		if skip.Lo > low {
			yield(ast.Range{Lo: low, Hi: skip.Lo - 1})
		}
		low = skip.Hi + 1
	}
	if low <= r.Hi {
		yield(ast.Range{Lo: low, Hi: r.Hi})
	}
}

func single(runes []rune) []ast.Range {
	out := make([]ast.Range, len(runes))
	for i, r := range runes {
		out[i] = ast.Range{Lo: r, Hi: r}
	}
	return out
}

// eachCased calls yield with every code point that may have a case variant.
func eachCased(yield func(rune)) {
	for _, cases := range unicode.CaseRanges {
		for r := rune(cases.Lo); r <= rune(cases.Hi); r++ { //nolint:gosec // a table holds code points
			yield(r)
		}
	}
}

// alternation is the length of one upper and lower case pair.
const alternation = 2
