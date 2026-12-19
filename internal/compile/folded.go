// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package compile

import (
	"slices"
	"unicode"

	"github.com/tom96da/re7/internal/ast"
)

// startsFolded tells whether every match starts with at least two characters, one of which has others that can stand
// for it. It reads the first characters only, as a pattern that is not searched for them is not to pay for more.
func startsFolded(n *ast.Node) bool {
	places, folded := 0, false
	headOf(n, &places, &folded)
	return places >= 2 && folded
}

// headOf counts the characters that n starts with, and reports whether the pattern goes on with a character after n.
func headOf(n *ast.Node, places *int, folded *bool) bool {
	switch n.Kind { //nolint:exhaustive // anything else ends the characters that every match starts with
	case ast.KindRune:
		*places++
		*folded = *folded || n.Fold && unicode.SimpleFold(n.Rune) != n.Rune
		return true
	case ast.KindEmpty, ast.KindAssert:
		return true
	case ast.KindGroup:
		return headOf(n.Subs[0], places, folded)
	case ast.KindConcat:
		for _, sub := range n.Subs {
			if !headOf(sub, places, folded) {
				return false
			}
		}
		return true
	}
	return false
}

func (l *later) Folded() ([][]rune, bool) { return foldedSets(l.tree, &l.rules) }

// foldedSets returns the characters that can stand at each of the first places of the pattern, or nil if there is no
// one literal that every match starts with, or none of its places has another character. It also tells whether the
// pattern is that literal with no group or assertion.
func foldedSets(tree *ast.Tree, rules *ast.Rules) ([][]rune, bool) {
	w := writer{rules: rules, pure: true}
	lits := w.node(tree.Root)
	if len(lits) != 1 || len(lits[0].runes) < 2 {
		return nil, false
	}
	// A place that no other character stands for has no set in the literal.
	sets := make([][]rune, len(lits[0].runes))
	for i, r := range lits[0].runes {
		sets[i] = []rune{r}
		if len(lits[0].sets) > 0 && len(lits[0].sets[i]) > 0 {
			sets[i] = lits[0].sets[i]
		}
	}
	if !slices.ContainsFunc(sets, func(set []rune) bool { return len(set) > 1 }) {
		return nil, false
	}
	return sets, lits[0].whole && w.pure
}
