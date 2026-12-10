// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package compile

import (
	"slices"

	"github.com/tom96da/re7/internal/ast"
)

// risky tells whether a repetition in n has a body that can match one text in many ways.
func risky(n *ast.Node) bool {
	if n.Kind == ast.KindRepeat && (n.Hi < 0 || n.Hi > 1) && ambiguous(n.Subs[0]) {
		return true
	}
	return slices.ContainsFunc(n.Subs, risky)
}

// ambiguous tells whether n has a repetition whose count is not fixed, or an alternation whose alternatives can
// start alike or match nothing.
func ambiguous(n *ast.Node) bool {
	if n.Kind == ast.KindRepeat && n.Lo != n.Hi || n.Kind == ast.KindAlt && overlapping(n.Subs) {
		return true
	}
	return slices.ContainsFunc(n.Subs, ambiguous)
}

func overlapping(alternatives []*ast.Node) bool {
	var seen []ast.Range
	for _, alternative := range alternatives {
		starts, known := startsOf(alternative)
		if !known || ranges(starts).meets(seen) {
			return true
		}
		seen = append(seen, starts...)
	}
	return false
}

// startsOf returns the characters that a match of n can start with, and false if n can match nothing or the
// characters are not told.
func startsOf(n *ast.Node) ([]ast.Range, bool) {
	switch n.Kind { //nolint:exhaustive // what is not read here is not told
	case ast.KindRune:
		if n.Fold {
			return nil, false
		}
		return []ast.Range{{Lo: n.Rune, Hi: n.Rune}}, true
	case ast.KindClass:
		if n.Fold || n.Negate {
			return nil, false
		}
		return n.Ranges, true
	case ast.KindConcat:
		if len(n.Subs) == 0 {
			return nil, false
		}
		return startsOf(n.Subs[0])
	case ast.KindGroup:
		return startsOf(n.Subs[0])
	case ast.KindRepeat:
		if n.Lo == 0 {
			return nil, false
		}
		return startsOf(n.Subs[0])
	case ast.KindAlt:
		return startsOfAll(n.Subs)
	}
	return nil, false
}

func startsOfAll(alternatives []*ast.Node) ([]ast.Range, bool) {
	var all []ast.Range
	for _, alternative := range alternatives {
		starts, known := startsOf(alternative)
		if !known {
			return nil, false
		}
		all = append(all, starts...)
	}
	return all, true
}

type ranges []ast.Range

func (rs ranges) meets(other []ast.Range) bool {
	for _, one := range rs {
		for _, two := range other {
			if one.Lo <= two.Hi && two.Lo <= one.Hi {
				return true
			}
		}
	}
	return false
}

// shortest returns how many characters a match of n has at the fewest.
func shortest(n *ast.Node) int {
	switch n.Kind { //nolint:exhaustive // what is not read here takes no character
	case ast.KindRune, ast.KindClass, ast.KindAny:
		return 1
	case ast.KindConcat:
		total := 0
		for _, sub := range n.Subs {
			total += shortest(sub)
		}
		return total
	case ast.KindGroup:
		return shortest(n.Subs[0])
	case ast.KindRepeat:
		return n.Lo * shortest(n.Subs[0])
	case ast.KindAlt:
		fewest := shortest(n.Subs[0])
		for _, sub := range n.Subs[1:] {
			fewest = min(fewest, shortest(sub))
		}
		return fewest
	}
	return 0
}
