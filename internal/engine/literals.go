// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"math"
	"sync/atomic"

	"github.com/tom96da/re7/internal/ast"
)

// Literals are what the matches of a pattern start with, each match with one of them.
type Literals struct {
	Needles []Needle // In the order in which the pattern tries them.
	// Exact tells that a match is a needle where the assertions of Before hold at its start and those of After at its
	// end, and that every group holds all of the match.
	Exact         bool
	Before, After []ast.Assertion
}

type Needle struct {
	Text string // As UTF-8.
	// Nil, or for each character of Text, nil or the characters that match there, of which that character is one.
	Sets [][]rune
}

type literalSet struct {
	exact         bool
	pivot         bool // The search looks for the Pivot instead.
	before, after []ast.Assertion
	forms         [3]atomic.Pointer[automaton] // UTF-8, Latin-1 and UTF-16, each made when a text of it is first searched.
}

const (
	formUTF8 = iota
	formLatin1
	formUTF16
)

func formOf[T Unit]() int {
	switch {
	case isUTF8[T]():
		return formUTF8
	case isLatin1[T]():
		return formLatin1
	}
	return formUTF16
}

// literals returns the literals in its second result only if this call found them.
func (p *Plan) literals(dfa bool) (*literalSet, *Literals) {
	if known := p.found.Load(); known != nil {
		return &known.literals, nil
	}
	found := p.Later.Literals()
	made := &finder{}
	if found != nil {
		made.literals.exact, made.literals.before, made.literals.after = found.Exact, found.Before, found.After
		// Avoids a run at each needle found, as a Pivot literal is rarer.
		if !found.Exact && dfa {
			made.find(p.Later)
			made.literals.pivot = made.code != nil
		}
	} else {
		none := &automaton{gaveUp: true}
		for i := range made.literals.forms {
			made.literals.forms[i].Store(none)
		}
	}
	p.found.CompareAndSwap(nil, made)
	return &p.found.Load().literals, found
}

func automatonFor[T Unit](p *Plan, set *literalSet, found *Literals) *automaton {
	form := formOf[T]()
	if auto := set.forms[form].Load(); auto != nil {
		return auto
	}
	// Avoids keeping the literals of a pattern of many words, which are found again for another encoding.
	if found == nil {
		found = p.Later.Literals()
	}
	set.forms[form].CompareAndSwap(nil, build(found.Needles, form))
	return set.forms[form].Load()
}

// searchLiterals reports false in its second result where the search is to go on without the literals.
func searchLiterals[M mode, T Unit](p *Code, m *Machine, s []T, from int) (bool, bool) {
	set, found := p.Plan.literals(p.DFA)
	if set.pivot {
		return searchPivot[M](p, m, s, from)
	}
	auto := automatonFor[T](p.Plan, set, found)
	switch {
	case auto.gaveUp:
		return false, false
	case auto.none:
		return false, true
	case set.exact:
		return searchExact[M](p, m, set, auto, s, from), true
	}
	return searchStarts[M](p, m, auto, s, from), true
}

func searchExact[M mode, T Unit](p *Code, m *Machine, set *literalSet, auto *automaton, s []T, from int) bool {
	for pos := from; ; {
		if m.checkpoint != nil {
			m.count()
		}
		start := leftmostIn(m, auto, s, pos)
		if start < 0 {
			return false
		}
		if end := exactEnd[M](p, set, auto, s, start); end >= 0 {
			for slot := 0; slot < len(m.caps); slot += SlotsPerGroup {
				m.caps[slot], m.caps[slot+1] = start, end
			}
			return true
		}
		pos = start + 1
	}
}

func searchStarts[M mode, T Unit](p *Code, m *Machine, auto *automaton, s []T, from int) bool {
	dfa := p.DFA
	for pos, tries := from, 0; ; tries++ {
		start := leftmostIn(m, auto, s, pos)
		if start < 0 {
			return false
		}
		// Avoids trying candidates that come so close that reading each character is cheaper, and gives the DFAs
		// one chance.
		if dfa && dense(from, start, tries) {
			dfa = false
			if found, ok := searchDFA[M](p, m, s, start); ok {
				return found
			}
		}
		if run[M](m, p, s, start) {
			return true
		}
		// Avoids reading the width of the character, as a needle starts only with a whole one.
		pos = start + 1
	}
}

// leftmostIn is leftmostStart, which with a checkpoint looks in windows of scanWindow units and calls it between them.
func leftmostIn[T Unit](m *Machine, auto *automaton, s []T, pos int) int {
	if len(s)-pos <= scanWindow || m.checkpoint == nil {
		return leftmostStart(auto, s, pos)
	}
	for {
		end := min(len(s), pos+scanWindow+auto.reach)
		if at := leftmostStart(auto, s[:end], pos); at >= 0 {
			return at
		}
		if end == len(s) {
			return -1
		}
		pos += scanWindow
		m.checkpoint()
	}
}

// leftmostRead returns -1 if no needle starts at pos or later. It reads each unit through the automaton.
func leftmostRead[T Unit](auto *automaton, s []T, pos int) int {
	next, ending, state := auto.next, auto.ending, auto.root
	for ; pos < len(s); pos++ {
		state = next[int(state)+classOf(auto, s[pos])]
		if state < ending {
			return firstStart(auto, s, state, pos+1)
		}
	}
	return -1
}

// firstStart returns where the needle starts that starts first among those that end at end, where the automaton is
// in state, and those that end later.
func firstStart[T Unit](auto *automaton, s []T, state uint32, end int) int {
	row := int(state) / auto.stride
	best := end - int(auto.longest[row])
	// A needle that starts before best is one that the state is in the middle of.
	for end < len(s) && end-int(auto.depth[row]) < best {
		state = auto.next[int(state)+classOf(auto, s[end])]
		end++
		row = int(state) / auto.stride
		if longest := int(auto.longest[row]); longest > 0 {
			best = min(best, end-longest)
		}
	}
	return best
}

// exactEnd returns where the match that starts at start ends, or -1 if there is none. Of the needles that start there,
// the match is the one that the pattern tries first and whose end the assertions allow.
func exactEnd[M mode, T Unit](p *Code, set *literalSet, auto *automaton, s []T, start int) int {
	if !holdAll[M](p, set.before, s, start) {
		return -1
	}
	state, depth, chosen, end := auto.root, int32(0), int32(math.MaxInt32), -1
	for pos := start; pos < len(s); {
		after := auto.next[int(state)+classOf(auto, s[pos])]
		row := int(after) / auto.stride
		// No needle that starts at start goes on with the unit where the state that follows has read fewer.
		if auto.depth[row] != depth+1 {
			break
		}
		state, depth = after, depth+1
		pos++
		if first := auto.first[row]; first >= 0 && first < chosen && holdAll[M](p, set.after, s, pos) {
			chosen, end = first, pos
		}
	}
	return end
}

func holdAll[M mode, T Unit](p *Code, assertions []ast.Assertion, s []T, pos int) bool {
	for _, assertion := range assertions {
		if !check[M](assertion, &p.Sets[p.Terminators], s, pos) {
			return false
		}
	}
	return true
}

func classOf[T Unit](auto *automaton, unit T) int {
	if isUTF16[T]() {
		if v := uint16(unit); v >= lowLimit {
			// Avoids looking through a list for the class of each unit.
			page := auto.pages[v/lowLimit]
			if page == nil {
				return 0
			}
			return int(page[v%lowLimit])
		}
	}
	return int(auto.low[uint8(unit)])
}
