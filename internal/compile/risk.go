// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package compile

import (
	"math/bits"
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

// oneWay tells whether n, which a loop comes back to, takes a text in one way only, as far as the characters that its
// parts can start with tell.
func oneWay(n *ast.Node) bool {
	open, one := openEnd(n, true)
	return one && open == nil
}

// openEnd reports whether n takes a text in one way only, and returns the characters that n can go on with where it
// can also end, as after a repetition whose count is not fixed. What follows must not start with one of them.
// Outside every loop, which looped tells, alternatives that can start alike are let be, as the search comes to them
// only once from each of the ways that lead there.
func openEnd(n *ast.Node, looped bool) ([]ast.Range, bool) {
	switch n.Kind { //nolint:exhaustive // a back reference and a lookaround are not told
	case ast.KindEmpty, ast.KindRune, ast.KindAny, ast.KindClass, ast.KindAssert:
		return nil, true
	case ast.KindGroup:
		return openEnd(n.Subs[0], looped)
	case ast.KindConcat:
		return openEndOfConcat(n.Subs, looped)
	case ast.KindAlt:
		var all []ast.Range
		for _, sub := range n.Subs {
			open, one := openEnd(sub, looped)
			if !one {
				return nil, false
			}
			all = append(all, open...)
		}
		return all, !looped || !overlapping(n.Subs)
	case ast.KindRepeat:
		return openEndOfRepeat(n, looped)
	}
	return nil, false
}

// openEndOfConcat reports whether subs one after another take a text in one way only, given that what follows them
// cannot start with a character that it returns, which are those that they can go on with where they can also end.
func openEndOfConcat(subs []*ast.Node, looped bool) ([]ast.Range, bool) {
	var open []ast.Range
	for _, sub := range subs {
		// What follows an open end must start with another character, which tells where the end is.
		if open != nil {
			if starts, known := startsOf(sub); !known || ranges(starts).meets(open) {
				return nil, false
			}
		}
		var one bool
		if open, one = openEnd(sub, looped); !one {
			return nil, false
		}
	}
	return open, true
}

// openEndOfRepeat reports whether the repetition n takes a text in one way only, given that what follows it cannot
// start with a character that it returns, which are those that n can go on with where it can also end.
func openEndOfRepeat(n *ast.Node, looped bool) ([]ast.Range, bool) {
	sub := n.Subs[0]
	open, one := openEnd(sub, looped || n.Hi < 0 || n.Hi > 1)
	starts, known := startsOf(sub)
	// An iteration follows an iteration, and so must tell where the one before it ends.
	if !one || open != nil && (!known || ranges(starts).meets(open)) {
		return nil, false
	}
	if n.Lo == n.Hi {
		return open, true
	}
	// The repetition can end or go on with another iteration, which starts as the body does.
	if !known {
		return nil, false
	}
	return append(slices.Clone(starts), open...), true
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

// crowded tells whether n has two repetitions without a limit that can take the same characters one right after the
// other, which can make one run backtrack in proportion to the square of the text.
func crowded(n *ast.Node) bool {
	// Avoids the search in a pattern with fewer than two repetitions, and gives up on one with more than the sets of
	// edges hold.
	count := unbounded(n)
	if count < 2 || count > maxEdgeLoops {
		return false
	}
	// Avoids growing the list of repetitions, whose length is known.
	c := crowding{loops: make([]loopStart, 0, count)}
	_, found := c.edges(n)
	return found
}

// maxEdgeLoops is how many repetitions without a limit the sets of edges can tell apart.
const maxEdgeLoops = 64

// crowding numbers the repetitions without a limit in the order that it reads them, with what their bodies can start
// with.
type crowding struct {
	loops []loopStart
}

type loopStart struct {
	body   *ast.Node
	starts startSet
	known  bool // The body can start only with starts.
	read   bool // Starts and known are set.
}

// startSet holds the characters below lowStarts by bit, and only whether there is any other.
type startSet struct {
	low    [4]uint64
	beyond bool
}

func (s *startSet) add(lo, hi rune) {
	for r := max(lo, 0); r <= min(hi, lowStarts-1); r++ {
		s.low[r/wordStarts] |= 1 << (r % wordStarts)
	}
	s.beyond = s.beyond || hi >= lowStarts
}

const (
	lowStarts  = 256
	wordStarts = 64
)

// meets tells whether the sets can share a character, which is assumed for two that both have some above the bits.
func (s *startSet) meets(other *startSet) bool {
	return s.low[0]&other.low[0]|s.low[1]&other.low[1]|s.low[2]&other.low[2]|s.low[3]&other.low[3] != 0 ||
		s.beyond && other.beyond
}

// startsOf finds the starts of a body once, and only for a repetition that is compared with another.
func (l *loopStart) startsOf() (*startSet, bool) {
	if !l.read {
		l.known, l.read = collect(l.body, &l.starts), true
	}
	return &l.starts, l.known
}

// collect adds the characters that a match of n can start with to set, and reports false if n can match nothing or
// the characters are not told.
func collect(n *ast.Node, set *startSet) bool {
	switch n.Kind { //nolint:exhaustive // what is not read here is not told
	case ast.KindRune:
		set.add(n.Rune, n.Rune)
		return !n.Fold
	case ast.KindClass:
		for _, rg := range n.Ranges {
			set.add(rg.Lo, rg.Hi)
		}
		return !n.Fold && !n.Negate
	case ast.KindConcat:
		return len(n.Subs) > 0 && collect(n.Subs[0], set)
	case ast.KindGroup:
		return collect(n.Subs[0], set)
	case ast.KindRepeat:
		return n.Lo > 0 && collect(n.Subs[0], set)
	case ast.KindAlt:
		for _, sub := range n.Subs {
			if !collect(sub, set) {
				return false
			}
		}
		return true
	}
	return false
}

// edges are the repetitions without a limit, as sets of their numbers, that a match of a node can begin with and
// end with.
type edges struct {
	first, last uint64
	empty       bool // The node can match the empty string.
}

// edges reads n once, and reports true as soon as it finds crowded repetitions.
func (c *crowding) edges(n *ast.Node) (edges, bool) {
	switch n.Kind { //nolint:exhaustive // what reads no character can match the empty string
	case ast.KindRune, ast.KindAny, ast.KindClass:
		return edges{}, false
	case ast.KindRepeat:
		body, found := c.edges(n.Subs[0])
		if found || n.Hi >= 0 {
			body.empty = body.empty || n.Lo == 0
			return body, found
		}
		bit := uint64(1) << len(c.loops)
		c.loops = append(c.loops, loopStart{body: n.Subs[0]})
		return edges{first: bit, last: bit, empty: n.Lo == 0 || body.empty}, false
	case ast.KindGroup:
		return c.edges(n.Subs[0])
	case ast.KindAlt:
		var all edges
		for _, sub := range n.Subs {
			one, found := c.edges(sub)
			if found {
				return edges{}, true
			}
			all.first, all.last = all.first|one.first, all.last|one.last
			all.empty = all.empty || one.empty
		}
		return all, false
	case ast.KindConcat:
		return c.concat(n.Subs)
	}
	return edges{empty: true}, false
}

func (c *crowding) concat(subs []*ast.Node) (edges, bool) {
	all := edges{empty: true}
	var open uint64
	for _, sub := range subs {
		one, found := c.edges(sub)
		if found || c.meets(open, one.first) {
			return edges{}, true
		}
		if all.empty {
			all.first |= one.first
		}
		if !one.empty {
			open = 0
		}
		open |= one.last
		all.empty = all.empty && one.empty
	}
	// What can end the concatenation is what can end just before a sub that would follow it.
	all.last = open
	return all, false
}

// meets tells whether a repetition in before can take the same characters as one in after.
func (c *crowding) meets(before, after uint64) bool {
	for one := before; one != 0; one &= one - 1 {
		for two := after; two != 0; two &= two - 1 {
			first, known := c.loops[bits.TrailingZeros64(one)].startsOf()
			second, alsoKnown := c.loops[bits.TrailingZeros64(two)].startsOf()
			if !known || !alsoKnown || first.meets(second) {
				return true
			}
		}
	}
	return false
}

// unbounded counts the repetitions without a limit in n.
func unbounded(n *ast.Node) int {
	count := 0
	if n.Kind == ast.KindRepeat && n.Hi < 0 {
		count++
	}
	for _, sub := range n.Subs {
		count += unbounded(sub)
	}
	return count
}

// shortest returns how many characters a match of n has at the fewest, and no more than math.MaxInt.
func shortest(n *ast.Node) int {
	switch n.Kind { //nolint:exhaustive // what is not read here takes no character
	case ast.KindRune, ast.KindClass, ast.KindAny:
		return 1
	case ast.KindConcat:
		total := 0
		for _, sub := range n.Subs {
			total = sumOf(total, shortest(sub))
		}
		return total
	case ast.KindGroup:
		return shortest(n.Subs[0])
	case ast.KindRepeat:
		// Keeps a count too high for any text from wrapping around to a length that a text can have.
		return productOf(n.Lo, shortest(n.Subs[0]))
	case ast.KindAlt:
		fewest := shortest(n.Subs[0])
		for _, sub := range n.Subs[1:] {
			fewest = min(fewest, shortest(sub))
		}
		return fewest
	}
	return 0
}
