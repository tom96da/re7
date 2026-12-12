// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package compile

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/engine"
)

// setInner finds a literal that a search can look for ahead of where a match starts, or one for each alternative
// of a pattern that is an alternation.
func setInner(code *engine.Code, tree *ast.Tree, rules *ast.Rules) []engine.Inner {
	if code.Prefix != "" || code.Anchored {
		return nil
	}
	alternatives := []*ast.Node{tree.Root}
	if top := outermost(tree.Root); top.Kind == ast.KindAlt {
		alternatives = top.Subs
	}
	if len(alternatives) > engine.MaxInners {
		return nil
	}
	inners := make([]engine.Inner, len(alternatives))
	for i, alternative := range alternatives {
		if !innerOf(code, alternative, rules, &inners[i]) {
			return nil
		}
	}
	return inners
}

// outermost returns what a pattern is inside the groups that wrap all of it.
func outermost(n *ast.Node) *ast.Node {
	for n.Kind == ast.KindGroup {
		n = n.Subs[0]
	}
	return n
}

// innerOf puts the rarest long literal that every match of n has in found, and reports whether there is one.
func innerOf(code *engine.Code, n *ast.Node, rules *ast.Rules, found *engine.Inner) bool {
	var walk inner
	walk.collect(n, rules)
	walk.flush()
	best := -1
	for i := range walk.found {
		c := &walk.found[i]
		if c.usable(rules) && rare(c.literal) && (best < 0 || len(c.literal) > len(walk.found[best].literal)) {
			best = i
		}
	}
	if best < 0 {
		return false
	}
	c := walk.found[best]
	found.Literal, found.Min, found.Max, found.Run, found.Before = c.literal, c.min, c.max, engine.AnyRun, c.before
	if c.max < 0 && c.loop.Kind != ast.KindAny {
		set := engine.Set{Ranges: c.loop.Ranges, Negate: c.loop.Negate, Fold: c.loop.Fold}
		if c.loop.Kind == ast.KindRune {
			set = engine.Set{Ranges: []ast.Range{{Lo: c.loop.Rune, Hi: c.loop.Rune}}}
		}
		code.Sets = append(code.Sets, set)
		found.Run = len(code.Sets) - 1
	}
	return true
}

// A candidate is a run of characters that every match has, and what comes before it.
type candidate struct {
	literal  string
	min, max int       // How many characters come before, and -1 where there is no bound.
	loops    int       // How many repetitions with no bound come before.
	loop     *ast.Node // What the first of them repeats.
	before   int       // How many characters can come before it at most.
	after    int       // How many characters, or repetitions of one, come after it.
}

// usable tells whether a search can find where a match starts from the literal.
func (c *candidate) usable(rules *ast.Rules) bool {
	if c.max >= 0 {
		return true
	}
	// A loop with no bound is read backward over the characters it takes, so it has to come right before the literal.
	if c.loops != 1 || c.after != 0 {
		return false
	}
	switch c.loop.Kind { //nolint:exhaustive // only these are one character
	case ast.KindAny:
		return true
	case ast.KindClass:
		return !c.loop.Fold || rules.Canonicalize == nil
	case ast.KindRune:
		return !c.loop.Fold
	}
	return false
}

type inner struct {
	found []candidate
	run   []rune
	start candidate // What came before the run.
	ahead candidate // What has come so far.
	done  bool      // Something that cannot be told the length of has come.
}

func (w *inner) flush() {
	if len(w.run) > 0 {
		w.start.literal = string(w.run)
		w.found = append(w.found, w.start)
		w.run = w.run[:0]
	}
}

func (w *inner) collect(n *ast.Node, rules *ast.Rules) {
	if w.done {
		return
	}
	switch n.Kind { //nolint:exhaustive // what is not read here ends the walk
	case ast.KindEmpty, ast.KindAssert:
	case ast.KindConcat, ast.KindGroup:
		for _, sub := range n.Subs {
			w.collect(sub, rules)
		}
	case ast.KindRune:
		w.character(n, rules)
	case ast.KindClass, ast.KindAny:
		w.flush()
		w.take(n, 1, 1)
	case ast.KindRepeat:
		w.flush()
		if one := repeated(n.Subs[0]); one != nil {
			w.take(one, n.Lo, n.Hi)
		} else {
			w.done = true
		}
	default:
		w.flush()
		w.done = true
	}
}

func (w *inner) character(n *ast.Node, rules *ast.Rules) {
	switch {
	case fixed(n, rules):
		if len(w.run) == 0 {
			w.start = w.ahead
		}
		w.run = append(w.run, n.Rune)
	case rules.CodeUnits && n.Rune > 0xffff:
		// Two units are one character here.
		w.flush()
		w.done = true
		return
	default:
		w.flush()
	}
	w.take(n, 1, 1)
}

func (w *inner) take(n *ast.Node, low, high int) {
	sofar := &w.ahead
	switch {
	case high < 0:
		if sofar.loops == 0 {
			sofar.loop, sofar.before = n, sofar.max
		}
		sofar.loops++
	case sofar.loops > 0:
		sofar.after++
	}
	sofar.min += low
	if high < 0 || sofar.max < 0 {
		sofar.max = -1
		return
	}
	sofar.max += high
}

func repeated(n *ast.Node) *ast.Node {
	for n.Kind == ast.KindGroup {
		n = n.Subs[0]
	}
	switch n.Kind { //nolint:exhaustive // only these are one character
	case ast.KindRune, ast.KindClass, ast.KindAny:
		return n
	}
	return nil
}

// rareShare is the share of the text that a literal can take at most, for a search to look for it.
const rareShare = 0.01

// rare tells whether a literal is likely to be found at few places of a text, as the bytes of it are in English.
func rare(literal string) bool {
	share := 1.0
	for i := range len(literal) {
		share *= byteShare(literal[i])
	}
	return share <= rareShare
}

// byLetterShare lists the lowercase letters of English from the most common.
const byLetterShare = "etaoinsrhdlucmfwgypbvkxjqz"

// The shares of a byte in English text, and of the first letter, which fall by a fifth for each rank.
const (
	spaceShare   = .18
	newlineShare = .02
	commaShare   = .015
	periodShare  = .012
	digitShare   = .003
	symbolShare  = .005
	otherShare   = .0005
	topLetter    = .12
	letterFall   = .8
	upperDivisor = 10
)

// byteShare is a rough share of a byte in the text that is searched, which is mostly English.
func byteShare(b byte) float64 {
	switch {
	case b == ' ':
		return spaceShare
	case b == '\n':
		return newlineShare
	case b == ',':
		return commaShare
	case b == '.':
		return periodShare
	case 'a' <= b && b <= 'z':
		return topLetter * math.Pow(letterFall, float64(strings.IndexByte(byLetterShare, b)))
	case 'A' <= b && b <= 'Z':
		return byteShare(b-'A'+'a') / upperDivisor
	case '0' <= b && b <= '9':
		return digitShare
	case b < utf8.RuneSelf:
		return symbolShare
	}
	return otherShare
}
