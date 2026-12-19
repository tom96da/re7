// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package compile

import (
	"slices"
	"sort"
	"unicode/utf8"

	"github.com/tom96da/re7/internal/ast"
)

// detached reports whether no string of the parts has, side by side, a character that can end the parts and the
// first character of the literal that comes after them.
func detached(parts []*ast.Node, literal string) bool {
	g := &neighbors{}
	whole := g.visit(&ast.Node{Kind: ast.KindConcat, Subs: parts})
	if g.unknown || whole.nullable {
		return false
	}
	first, _ := utf8.DecodeRuneInString(literal)
	endChars := g.charsOf(whole.last)
	for _, j := range g.joins {
		if g.anyTakes(j.after, first) && g.anyOverlaps(j.before, endChars) {
			return false
		}
	}
	return true
}

// neighbors collects the pairs of characters that can be side by side in a string of a pattern, as pairs of the
// groups of leaves that end one and start the other.
type neighbors struct {
	leaves  []*ast.Node
	joins   []join
	unknown bool // A node that this does not read was met.
}

// join is two groups of leaves, where one of the first can be side by side with one of the second.
type join struct{ before, after []int }

// ends is what a node can start and end with, as indexes of leaves.
type ends struct {
	nullable    bool
	first, last []int
}

func (g *neighbors) visit(n *ast.Node) ends {
	switch n.Kind { //nolint:exhaustive // look-around and back references are not read
	case ast.KindRune, ast.KindClass, ast.KindAny:
		g.leaves = append(g.leaves, n)
		at := []int{len(g.leaves) - 1}
		return ends{first: at, last: at}
	case ast.KindEmpty, ast.KindAssert:
		return ends{nullable: true}
	case ast.KindGroup:
		return g.visit(n.Subs[0])
	case ast.KindConcat:
		return g.concat(n.Subs)
	case ast.KindAlt:
		return g.alternation(n.Subs)
	case ast.KindRepeat:
		return g.repeat(n)
	}
	g.unknown = true
	return ends{nullable: true}
}

func (g *neighbors) concat(subs []*ast.Node) ends {
	total := ends{nullable: true}
	for _, sub := range subs {
		next := g.visit(sub)
		g.joins = append(g.joins, join{total.last, next.first})
		if total.nullable {
			total.first = slices.Concat(total.first, next.first)
		}
		if next.nullable {
			total.last = slices.Concat(total.last, next.last)
		} else {
			total.last = next.last
		}
		total.nullable = total.nullable && next.nullable
	}
	return total
}

func (g *neighbors) alternation(subs []*ast.Node) ends {
	var total ends
	for _, sub := range subs {
		next := g.visit(sub)
		total.nullable = total.nullable || next.nullable
		total.first = slices.Concat(total.first, next.first)
		total.last = slices.Concat(total.last, next.last)
	}
	return total
}

func (g *neighbors) repeat(n *ast.Node) ends {
	if n.Hi == 0 {
		return ends{nullable: true}
	}
	body := g.visit(n.Subs[0])
	if n.Hi < 0 || n.Hi > 1 {
		g.joins = append(g.joins, join{body.last, body.first})
	}
	body.nullable = body.nullable || n.Lo == 0
	return body
}

func (g *neighbors) charsOf(leaves []int) charSet {
	var set charSet
	for _, at := range leaves {
		switch n := g.leaves[at]; {
		case unlisted(n):
			return charSet{all: true}
		case n.Kind == ast.KindRune:
			set.ranges = append(set.ranges, ast.Range{Lo: n.Rune, Hi: n.Rune})
		default:
			set.ranges = append(set.ranges, n.Ranges...)
		}
	}
	slices.SortFunc(set.ranges, func(a, b ast.Range) int { return int(a.Lo) - int(b.Lo) })
	merged := set.ranges[:0]
	for _, r := range set.ranges {
		if last := len(merged) - 1; last >= 0 && r.Lo <= merged[last].Hi+1 {
			merged[last].Hi = max(merged[last].Hi, r.Hi)
		} else {
			merged = append(merged, r)
		}
	}
	set.ranges = merged
	return set
}

func (g *neighbors) anyTakes(leaves []int, r rune) bool {
	for _, at := range leaves {
		switch n := g.leaves[at]; {
		case n.Kind == ast.KindAny || n.Fold:
			return true
		case n.Kind == ast.KindRune:
			if n.Rune == r {
				return true
			}
		default:
			if slices.ContainsFunc(n.Ranges, func(each ast.Range) bool { return each.Lo <= r && r <= each.Hi }) != n.Negate {
				return true
			}
		}
	}
	return false
}

func (g *neighbors) anyOverlaps(leaves []int, set charSet) bool {
	if set.all {
		return len(leaves) > 0
	}
	for _, at := range leaves {
		switch n := g.leaves[at]; {
		case unlisted(n):
			return true
		case n.Kind == ast.KindRune:
			if set.has(n.Rune) {
				return true
			}
		default:
			if slices.ContainsFunc(n.Ranges, set.meets) {
				return true
			}
		}
	}
	return false
}

// charSet is the characters that some leaves can take, as sorted ranges that do not touch, or all of them.
type charSet struct {
	ranges []ast.Range
	all    bool
}

func (s charSet) has(r rune) bool { return s.meets(ast.Range{Lo: r, Hi: r}) }

func (s charSet) meets(r ast.Range) bool {
	i := sort.Search(len(s.ranges), func(i int) bool { return s.ranges[i].Hi >= r.Lo })
	return i < len(s.ranges) && s.ranges[i].Lo <= r.Hi
}

// unlisted is a leaf of which the characters are not listed by its ranges, which is taken to take all of them.
func unlisted(n *ast.Node) bool { return n.Kind == ast.KindAny || n.Fold || n.Negate }
