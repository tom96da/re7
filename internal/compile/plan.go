// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package compile

import (
	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/engine"
)

// plan chooses how a search of the program looks for where a match starts, and makes what the search needs.
func plan(code *engine.Code, tree *ast.Tree, rules ast.Rules, inners []engine.Inner) {
	led := code.Prefix == "" && !code.Anchored && len(inners) == 0 && literalLed(tree.Root, &rules)
	if code.DFA = forDFA(code); code.DFA || led || code.Folded {
		deferred := &later{tree: tree, rules: rules}
		deferred.Later = deferred
		deferred.Inners = inners
		code.Plan = &deferred.Plan
	} else if len(inners) > 0 {
		code.Plan = &engine.Plan{Inners: inners}
	}
	code.Find = findOf(code, len(inners) > 0, led)
	if code.Find == engine.FindEndAnchored {
		setEndsWithLiteral(code, tree.Root, &rules)
	}
}

// findOf chooses how a search looks for where a match starts, from what the first of the ways that can be taken needs.
func findOf(code *engine.Code, inner, led bool) engine.Find {
	switch {
	case code.Anchored:
		return engine.FindAnchored
	case code.EndAnchored && code.DFA:
		return engine.FindEndAnchored
	case code.Prefix != "":
		return engine.FindPrefix
	case inner:
		return engine.FindInner
	case led:
		return engine.FindLiterals
	case code.DFA:
		// Whether there is a literal to look for is found at the first search, and the places of the first characters
		// are looked for if there is none.
		return engine.FindPivot
	case code.Folded:
		return engine.FindFolded
	}
	return engine.FindScan
}
