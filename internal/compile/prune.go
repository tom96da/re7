// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package compile

import "github.com/tom96da/re7/internal/ast"

// prune returns n without the parts that emit nothing, or nil if n emits nothing at all. It does not change n.
// Such parts do not count toward the limit on instructions, but every copy of a repetition walks them.
func prune(n *ast.Node) *ast.Node {
	if n.Kind == ast.KindEmpty || n.Kind == ast.KindRepeat && n.Hi == 0 {
		return nil
	}
	if subs := pruneSubs(n); subs != nil {
		changed := *n
		changed.Subs = subs
		n = &changed
	}
	if n.Kind == ast.KindConcat && len(n.Subs) == 0 {
		return nil
	}
	return n
}

// pruneSubs returns what the children of n are to be, or nil if they stay as they are.
func pruneSubs(n *ast.Node) []*ast.Node {
	var subs []*ast.Node
	for i, sub := range n.Subs {
		kept := prune(sub)
		// An alternative, and what a group or a repetition holds, is there even when it is empty.
		if kept == nil && n.Kind != ast.KindConcat {
			kept = emptied(sub)
		}
		if subs == nil && kept != sub {
			subs = append(make([]*ast.Node, 0, len(n.Subs)), n.Subs[:i]...)
		}
		if subs != nil && kept != nil {
			subs = append(subs, kept)
		}
	}
	return subs
}

// emptied returns an empty node to stand in for n, which is n itself if it is empty already.
func emptied(n *ast.Node) *ast.Node {
	if n.Kind == ast.KindEmpty {
		return n
	}
	return &ast.Node{Kind: ast.KindEmpty}
}
