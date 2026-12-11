// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package compile

import (
	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/engine"
)

// setPivot lets a search look for a literal that every match has after a part with no bound, where the search has no
// other literal to look for.
func setPivot(code *engine.Code, deferred *later) {
	// A pattern without a part with no bound is found to have no literal when the literal is looked for.
	if code.Anchored || code.Prefix != "" || len(code.Inners) > 0 {
		return
	}
	// Avoids an allocation of its own, as the literal is found later from the same pattern.
	code.Pivot = &deferred.pivot
}

// later finds out what a search of a program that can be run as a DFA needs, from the pattern, once it needs it.
type later struct {
	tree  *ast.Tree
	rules ast.Rules
	pivot engine.Pivot
}

func (l *later) Reverse() *engine.Code { return reverse(l.tree, l.rules) }

func (l *later) Crowded() bool { return crowded(l.tree.Root) }

func (l *later) Pivot() (string, *engine.Code) { return pivot(l.tree, l.rules) }

// pivot returns the literal with the part before it compiled from right to left, or nil if there is none.
func pivot(tree *ast.Tree, rules ast.Rules) (string, *engine.Code) {
	parts := spread(tree.Root, nil)
	literal, at := pivotOf(parts, &rules)
	if at < 0 {
		return "", nil
	}
	before := &ast.Node{Kind: ast.KindConcat, Subs: parts[:at]}
	return literal, reverse(&ast.Tree{Root: before, NumGroups: tree.NumGroups}, rules)
}

// spread appends the parts of the sequence that n is to parts, with its groups and inner sequences opened.
func spread(n *ast.Node, parts []*ast.Node) []*ast.Node {
	switch n.Kind { //nolint:exhaustive // anything else is one part
	case ast.KindGroup:
		return spread(n.Subs[0], parts)
	case ast.KindConcat:
		for _, sub := range n.Subs {
			parts = spread(sub, parts)
		}
		return parts
	}
	return append(parts, n)
}

// pivotOf returns the longest rare literal among the parts that comes after a part with no bound, and where it
// starts, or -1.
func pivotOf(parts []*ast.Node, rules *ast.Rules) (string, int) {
	best, where := "", -1
	open := false // A part so far has no bound.
	for i := 0; i < len(parts); {
		end := i
		for end < len(parts) && parts[end].Kind == ast.KindRune && fixed(parts[end], rules) {
			end++
		}
		if end == i {
			open = open || unbounded(parts[i]) > 0
			i++
			continue
		}
		runes := make([]rune, 0, end-i)
		for _, part := range parts[i:end] {
			runes = append(runes, part.Rune)
		}
		if literal := string(runes); open && rare(literal) && len(literal) > len(best) {
			best, where = literal, i
		}
		i = end
	}
	return best, where
}
