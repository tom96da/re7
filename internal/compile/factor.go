// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package compile

import (
	"slices"

	"github.com/tom96da/re7/internal/ast"
)

// factored returns the alternatives with what neighbors share taken out in front of them, and with
// neighbors that are one character merged into one class. Both keep the order of the alternatives.
func factored(subs []*ast.Node) []*ast.Node {
	return merged(prefixed(unwrapped(subs)))
}

// unwrapped returns the alternatives without the sequence of one that a group without capture leaves around
// what it holds.
func unwrapped(subs []*ast.Node) []*ast.Node {
	var out []*ast.Node
	for i, sub := range subs {
		bare := sub
		for bare.Kind == ast.KindConcat && len(bare.Subs) == 1 {
			bare = bare.Subs[0]
		}
		// Avoids copying the alternatives when none is wrapped.
		if bare != sub && out == nil {
			out = slices.Clone(subs)
		}
		if out != nil {
			out[i] = bare
		}
	}
	if out == nil {
		return subs
	}
	return out
}

func prefixed(subs []*ast.Node) []*ast.Node {
	var out []*ast.Node
	for i := 0; i < len(subs); {
		end := i + 1
		for end < len(subs) && alike(first(subs[i]), first(subs[end])) {
			end++
		}
		if end-i < 2 { //nolint:mnd // one alternative has no neighbor to share with
			if out != nil {
				out = append(out, subs[i])
			}
			i++
			continue
		}
		// Avoids copying the alternatives when none shares anything.
		if out == nil {
			out = append(make([]*ast.Node, 0, len(subs)), subs[:i]...)
		}
		out = append(out, shared(subs[i:end]))
		i = end
	}
	if out == nil {
		return subs
	}
	return out
}

// empty stands for every alternative that nothing remains of. Nothing changes a node while compiling.
//
//nolint:gochecknoglobals // avoids allocating a node for each one
var empty = &ast.Node{Kind: ast.KindEmpty}

func shared(run []*ast.Node) *ast.Node {
	count := pieceCount(run[0])
	for _, sub := range run[1:] {
		count = min(count, pieceCount(sub))
	}
	length := 1
	for length < count && agree(run, length) {
		length++
	}
	// Avoids an allocation for each node and each list.
	nodes := make([]ast.Node, 2, 2+len(run)) //nolint:mnd // the sequence and the alternation
	subs := make([]*ast.Node, length+1+len(run))
	for i := range length {
		subs[i] = piece(run[0], i)
	}
	rests := subs[length+1:]
	for i, sub := range run {
		rests[i] = remainder(&nodes, sub, length)
	}
	nodes[1] = ast.Node{Kind: ast.KindAlt, Subs: rests}
	subs[length] = &nodes[1]
	nodes[0] = ast.Node{Kind: ast.KindConcat, Subs: subs[:length+1]}
	return &nodes[0]
}

func agree(run []*ast.Node, index int) bool {
	want := piece(run[0], index)
	return !slices.ContainsFunc(run[1:], func(sub *ast.Node) bool { return !alike(piece(sub, index), want) })
}

func piece(n *ast.Node, index int) *ast.Node {
	if n.Kind == ast.KindConcat {
		return n.Subs[index]
	}
	return n
}

func pieceCount(n *ast.Node) int {
	if n.Kind == ast.KindConcat {
		return len(n.Subs)
	}
	return 1
}

func first(n *ast.Node) *ast.Node {
	if n.Kind == ast.KindConcat && len(n.Subs) > 0 {
		return n.Subs[0]
	}
	return n
}

// A sequence of several pieces takes its node from nodes, which has room for all of them.
func remainder(nodes *[]ast.Node, sub *ast.Node, skip int) *ast.Node {
	if sub.Kind != ast.KindConcat {
		if skip == 0 {
			return sub
		}
		return empty
	}
	switch rest := sub.Subs[skip:]; len(rest) {
	case 0:
		return empty
	case 1:
		return rest[0]
	default:
		*nodes = append(*nodes, ast.Node{Kind: ast.KindConcat, Subs: rest})
		return &(*nodes)[len(*nodes)-1]
	}
}

// alike reports whether the nodes are one character, or one assertion, that is the same. Anything with a
// repetition or a group inside would have its paths through the program joined, which changes the result.
func alike(one, other *ast.Node) bool {
	if one.Kind != other.Kind || one.Fold != other.Fold {
		return false
	}
	switch one.Kind { //nolint:exhaustive // only what consumes one character, or asserts, is shared
	case ast.KindRune:
		return one.Rune == other.Rune
	case ast.KindAny:
		return true
	case ast.KindClass:
		return one.Negate == other.Negate && slices.Equal(one.Ranges, other.Ranges)
	case ast.KindAssert:
		return one.Assert == other.Assert
	}
	return false
}

func merged(subs []*ast.Node) []*ast.Node {
	var out []*ast.Node
	for i := 0; i < len(subs); {
		end := i + 1
		for end < len(subs) && joinable(subs[i], subs[end]) {
			end++
		}
		if end-i < 2 { //nolint:mnd // one alternative has no neighbor to join
			if out != nil {
				out = append(out, subs[i])
			}
			i++
			continue
		}
		// Avoids copying the alternatives when none can be joined.
		if out == nil {
			out = append(make([]*ast.Node, 0, len(subs)), subs[:i]...)
		}
		out = append(out, class(subs[i:end]))
		i = end
	}
	if out == nil {
		return subs
	}
	return out
}

func joinable(one, other *ast.Node) bool {
	return oneCharacter(one) && oneCharacter(other) && one.Fold == other.Fold
}

func oneCharacter(n *ast.Node) bool {
	return n.Kind == ast.KindRune || n.Kind == ast.KindClass && !n.Negate
}

func class(run []*ast.Node) *ast.Node {
	total := 0
	for _, sub := range run {
		total += max(len(sub.Ranges), 1)
	}
	// Avoids growing the list again and again.
	ranges := make([]ast.Range, 0, total)
	for _, sub := range run {
		if sub.Kind == ast.KindRune {
			ranges = append(ranges, ast.Range{Lo: sub.Rune, Hi: sub.Rune})
		} else {
			ranges = append(ranges, sub.Ranges...)
		}
	}
	return &ast.Node{Kind: ast.KindClass, Ranges: ranges, Fold: run[0].Fold}
}
