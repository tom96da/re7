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
	if code.DFA = forDFA(code); code.DFA || led {
		deferred := &later{tree: tree, rules: rules}
		deferred.Later = deferred
		deferred.Inners = inners
		code.Plan = &deferred.Plan
	} else if len(inners) > 0 {
		code.Plan = &engine.Plan{Inners: inners}
	}
	switch {
	case code.Anchored:
		code.Find = engine.FindAnchored
	case code.EndAnchored && code.DFA:
		code.Find = engine.FindEndAnchored
	case code.Prefix != "":
		code.Find = engine.FindPrefix
	case len(inners) > 0:
		code.Find = engine.FindInner
	case led:
		code.Find = engine.FindLiterals
	case code.DFA:
		// Whether there is a literal to look for is found at the first search.
		code.Find = engine.FindPivot
	}
}
