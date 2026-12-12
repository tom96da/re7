// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package compile

import (
	"slices"
	"unicode"
	"unicode/utf8"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/engine"
)

const maxNeedles = 1 << 18

// maxMembers is how many characters a class has at most for each of them to start a literal.
const maxMembers = 16

// literalLed tells whether every match of n starts with a literal of an alternation, after assertions only.
func literalLed(n *ast.Node, rules *ast.Rules) bool {
	alt := leadingAlt(n)
	return alt != nil && !slices.ContainsFunc(alt.Subs, func(sub *ast.Node) bool { return !startsLiteral(sub, rules) })
}

// leadingAlt returns the alternation that n starts with, inside groups and after assertions, or nil.
func leadingAlt(n *ast.Node) *ast.Node {
	switch n.Kind { //nolint:exhaustive // anything else is no alternation
	case ast.KindGroup:
		return leadingAlt(n.Subs[0])
	case ast.KindAlt:
		return n
	case ast.KindConcat:
		for _, sub := range n.Subs {
			if !zeroWidth(sub) {
				return leadingAlt(sub)
			}
		}
	}
	return nil
}

func zeroWidth(n *ast.Node) bool { return n.Kind == ast.KindEmpty || n.Kind == ast.KindAssert }

func startsLiteral(n *ast.Node, rules *ast.Rules) bool {
	switch n.Kind { //nolint:exhaustive // anything else starts with no such character
	case ast.KindRune:
		return literalRune(n.Rune, rules)
	case ast.KindClass:
		return len(members(n, rules)) > 0
	case ast.KindGroup:
		return startsLiteral(n.Subs[0], rules)
	case ast.KindRepeat:
		return n.Lo > 0 && startsLiteral(n.Subs[0], rules)
	case ast.KindAlt:
		return !slices.ContainsFunc(n.Subs, func(sub *ast.Node) bool { return !startsLiteral(sub, rules) })
	case ast.KindConcat:
		for _, sub := range n.Subs {
			if !zeroWidth(sub) {
				return startsLiteral(sub, rules)
			}
		}
	}
	return false
}

// literalRune tells whether a character of the pattern stands for the same character, or its case variants, in every
// encoding.
func literalRune(r rune, rules *ast.Rules) bool {
	// U+FFFD also stands for bytes that are no character, and a surrogate is half of one.
	return r != utf8.RuneError && (r < 0xd800 || r > 0xdfff) && (!rules.CodeUnits || r <= 0xffff)
}

// members returns the characters of a class that a literal can have, or nil if the class has too many or another kind.
func members(n *ast.Node, rules *ast.Rules) []rune {
	if n.Negate {
		return nil
	}
	var found []rune
	for _, rg := range n.Ranges {
		if rg.Hi-rg.Lo >= maxMembers || len(found)+int(rg.Hi-rg.Lo) >= maxMembers {
			return nil
		}
		for r := rg.Lo; r <= rg.Hi; r++ {
			if !literalRune(r, rules) {
				return nil
			}
			found = append(found, r)
		}
	}
	// The case variants of the characters of a class are not counted with them.
	if n.Fold && len(found) != 1 {
		return nil
	}
	return found
}

func (l *later) Literals() *engine.Literals { return literals(l.tree, &l.rules) }

func literals(tree *ast.Tree, rules *ast.Rules) *engine.Literals {
	alt := leadingAlt(tree.Root)
	if alt == nil {
		return nil
	}
	w := writer{rules: rules, pure: true}
	written := w.node(alt)
	found := &engine.Literals{Needles: make([]engine.Needle, len(written))}
	whole := true
	for i, lit := range written {
		if len(lit.runes) == 0 {
			return nil
		}
		whole = whole && lit.whole
		found.Needles[i] = engine.Needle{Text: string(lit.runes), Sets: lit.sets}
	}
	if whole && w.pure {
		shape := frame{rules: rules}
		found.Exact = shape.walk(tree.Root) && shape.alt == alt && shape.groups == tree.NumGroups
		found.Before, found.After = shape.before, shape.after
	}
	return found
}

type literal struct {
	runes []rune
	sets  [][]rune // Nil, or for each rune, nil or the characters that match there.
	whole bool     // The literal is all of the match.
}

type writer struct {
	rules *ast.Rules
	pure  bool // No assertion or group is among the literals.
}

func (w *writer) node(n *ast.Node) []literal {
	switch n.Kind { //nolint:exhaustive // anything else ends the literals
	case ast.KindEmpty:
		return []literal{{whole: true}}
	case ast.KindAssert:
		w.pure = false
		return []literal{{whole: true}}
	case ast.KindRune:
		return w.character(n.Rune, n.Fold)
	case ast.KindClass:
		return w.class(n)
	case ast.KindGroup:
		w.pure = false
		return w.node(n.Subs[0])
	case ast.KindConcat:
		return w.concat(n.Subs)
	case ast.KindAlt:
		var all []literal
		for _, sub := range n.Subs {
			if all = append(all, w.node(sub)...); len(all) > maxNeedles {
				return []literal{{}}
			}
		}
		return all
	case ast.KindRepeat:
		return w.repeat(n)
	}
	return []literal{{}}
}

const maxCopies = 4

func (w *writer) repeat(n *ast.Node) []literal {
	if n.Hi >= 0 && n.Hi <= maxCopies {
		body := clipped(w.node(n.Subs[0]))
		lits := []literal{{whole: true}}
		for range n.Lo {
			lits = extended(lits, body)
		}
		return extended(lits, optional(body, n.Hi-n.Lo, n.Lazy))
	}
	if n.Lo == 0 {
		return []literal{{}}
	}
	lits := w.node(n.Subs[0])
	for i := range lits {
		lits[i].whole = false
	}
	return lits
}

// optional returns the literals of up to count copies of body, the most first, or the fewest first if lazy.
func optional(body []literal, count int, lazy bool) []literal {
	if count == 0 {
		return []literal{{whole: true}}
	}
	more := extended(clipped(body), optional(body, count-1, lazy))
	if lazy {
		return append([]literal{{whole: true}}, more...)
	}
	return append(more, literal{whole: true})
}

// clipped returns copies of the literals that a literal written after one of them does not write over.
func clipped(lits []literal) []literal {
	out := make([]literal, len(lits))
	for i, lit := range lits {
		out[i] = literal{runes: slices.Clip(lit.runes), sets: slices.Clip(lit.sets), whole: lit.whole}
	}
	return out
}

func (w *writer) character(r rune, fold bool) []literal {
	if !literalRune(r, w.rules) {
		return []literal{{}}
	}
	lit := literal{runes: []rune{r}, whole: true}
	if fold {
		if set := w.variants(r); len(set) > 1 {
			lit.sets = [][]rune{set}
		}
	}
	return []literal{lit}
}

// variants returns the characters that match r where case is ignored, r among them.
func (w *writer) variants(r rune) []rune {
	set := []rune{r}
	keep := func(f rune) {
		// In code units, a character beyond them cannot be one.
		if !w.rules.CodeUnits || f <= 0xffff {
			set = append(set, f)
		}
	}
	if w.rules.Canonicalize != nil {
		eachVariant(r, w.rules.Canonicalize, keep)
		return set
	}
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		keep(f)
	}
	return set
}

func (w *writer) class(n *ast.Node) []literal {
	found := members(n, w.rules)
	if found == nil {
		return []literal{{}}
	}
	if n.Fold {
		return w.character(found[0], true)
	}
	lits := make([]literal, len(found))
	for i, r := range found {
		lits[i] = literal{runes: []rune{r}, whole: true}
	}
	return lits
}

func (w *writer) concat(subs []*ast.Node) []literal {
	lits := []literal{{whole: true}}
	for _, sub := range subs {
		if !slices.ContainsFunc(lits, func(lit literal) bool { return lit.whole }) {
			break
		}
		lits = extended(lits, w.node(sub))
	}
	return lits
}

// extended returns each of the literals that are whole followed by each of next, or the literals cut there if that
// would make too many.
func extended(lits, next []literal) []literal {
	if len(lits)*len(next) > maxNeedles {
		for i := range lits {
			lits[i].whole = false
		}
		return lits
	}
	return joined(lits, next)
}

func joined(lits, next []literal) []literal {
	// Avoids copying each literal for a part that is one literal, as most parts are.
	if len(next) == 1 {
		for i := range lits {
			if lits[i].whole {
				lits[i] = lits[i].followedBy(&next[0], false)
			}
		}
		return lits
	}
	out := make([]literal, 0, len(lits)*len(next))
	for i := range lits {
		if !lits[i].whole {
			out = append(out, lits[i])
			continue
		}
		for j := range next {
			out = append(out, lits[i].followedBy(&next[j], true))
		}
	}
	return out
}

// followedBy returns the literal with next after it, in a copy if apart is set.
func (lit literal) followedBy(next *literal, apart bool) literal {
	runes, sets := lit.runes, lit.sets
	if apart {
		runes, sets = slices.Clip(runes), slices.Clip(sets)
	}
	if sets == nil && next.sets != nil {
		sets = make([][]rune, len(runes), len(runes)+len(next.runes))
	}
	if sets != nil {
		sets = append(sets, next.sets...)
		if next.sets == nil {
			sets = append(sets, make([][]rune, len(next.runes))...)
		}
	}
	return literal{runes: append(runes, next.runes...), sets: sets, whole: next.whole}
}

// frame is what a pattern has around the alternation of its literals.
type frame struct {
	rules         *ast.Rules
	alt           *ast.Node
	before, after []ast.Assertion
	groups        int
}

// walk reports whether the pattern is the alternation with assertions and groups around it, and nothing else.
func (f *frame) walk(n *ast.Node) bool {
	switch n.Kind { //nolint:exhaustive // anything else is more than the literals
	case ast.KindEmpty:
		return true
	case ast.KindAssert:
		if f.alt == nil {
			f.before = append(f.before, assertion(n, f.rules))
		} else {
			f.after = append(f.after, assertion(n, f.rules))
		}
		return true
	case ast.KindGroup:
		// A group holds all of the match only if the alternation is in it.
		outside := f.alt == nil
		f.groups++
		return f.walk(n.Subs[0]) && outside && f.alt != nil
	case ast.KindConcat:
		return !slices.ContainsFunc(n.Subs, func(sub *ast.Node) bool { return !f.walk(sub) })
	case ast.KindAlt:
		if f.alt != nil {
			return false
		}
		f.alt = n
		return true
	}
	return false
}
