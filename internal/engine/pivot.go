// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"sync/atomic"
	"unicode/utf8"
)

// finder is what the first search of a program with a Pivot or with Literals makes from the pattern.
type finder struct {
	before

	encoded  atomic.Pointer[encodings]
	literals literalSet
}

// before is the literal that every match has after a part with no bound, with the part.
type before struct {
	literal string
	code    *Code
	// The part never takes the first character of the literal, so a match that starts before a literal found
	// cannot have its own literal after that one.
	disjoint bool
	taken    [asciiWords]uint64 // The ASCII characters that the part can take.
}

const asciiWords = utf8.RuneSelf / wordBits

// takes reports whether the part can take c, and true for any c outside ASCII, which it does not tell.
func (b *before) takes(c rune) bool {
	return c >= utf8.RuneSelf || b.taken[c/wordBits]&(1<<(c%wordBits)) != 0
}

// finder returns the literal and the part before it, which are found once.
func (p *Plan) finder() *finder {
	if known := p.found.Load(); known != nil {
		return known
	}
	made := &finder{}
	made.find(p.Later)
	p.found.CompareAndSwap(nil, made)
	return p.found.Load()
}

// find leaves the part nil if there is no literal after one.
func (b *before) find(later Later) {
	b.literal, b.code = later.Pivot()
	if b.code != nil {
		first, _ := utf8.DecodeRuneInString(b.literal)
		b.disjoint = !b.code.takesAnywhere(first)
		for c := range rune(utf8.RuneSelf) {
			if b.code.takesAnywhere(c) {
				b.taken[c/wordBits] |= 1 << (c % wordBits)
			}
		}
	}
}

// takesAnywhere reports whether an instruction of a program compiled from right to left takes r.
func (p *Code) takesAnywhere(r rune) bool {
	for pc := range p.Insts {
		if p.Insts[pc].Op == OpBack && p.accepts(&p.Insts[pc+1], r) {
			return true
		}
	}
	return false
}

// searchPivot reports false in its second result where the search is to go on without the literal.
func searchPivot[M mode, T Unit](p *Code, m *Machine, s []T, from int) (bool, bool) {
	part := p.Plan.finder()
	if part.code == nil || m.learned.oracle.failed || !m.made(p) {
		return false, false
	}
	if m.dfas[2] == nil {
		m.dfas[2] = newDFA(part.code, true)
	}
	scan := pivotScan{from: from, floor: from, reached: from}
	for pos := from; ; {
		if m.checkpoint != nil {
			m.count()
		}
		found, _ := indexOf(m, part.literal, &part.encoded, s, pos)
		if found < 0 {
			return false, true
		}
		start, end, result := around[M](p, m, &part.before, s, &scan, found)
		switch result {
		case pivotMatch:
			return capture[M](p, m, s, start, end), true
		case pivotAgain:
			return searchDFA[M](p, m, s, from)
		case pivotFailed:
			m.learned.oracle.failed = true
			return false, false
		case pivotNone:
		}
		scan.floor, pos = found, found+1
	}
}

// pivotScan is how far the reading around the literals found so far has gone.
type pivotScan struct {
	from    int // Where the search began.
	floor   int // How far back a reading back goes, which is where the last literal was found.
	reached int // Where the last reading on stopped.
}

type pivotResult uint8

const (
	pivotNone   pivotResult = iota // No match has the literal where it was found.
	pivotMatch                     // A match has it.
	pivotAgain                     // The literals are left for a search from where the search began.
	pivotFailed                    // The DFAs gave up.
)

// around reads back from the literal found at found to where a match with it starts at the earliest, and on from
// there to where that match ends.
func around[M mode, T Unit](
	p *Code, m *Machine, part *before, s []T, scan *pivotScan, found int,
) (int, int, pivotResult) {
	// Avoids reading the same text again and again, which takes time in the square of its length.
	if found < scan.reached {
		return 0, 0, pivotAgain
	}
	m.useCheckpoint(m.dfas[2], m.dfas[0])
	start, stop, ok := matchStart[M](m.dfas[2], s, scan.floor, found)
	switch {
	case !ok:
		return 0, 0, pivotFailed
	case stop < 0 && scan.floor > scan.from:
		// A start before the floor was not read back to.
		return 0, 0, pivotAgain
	case start < 0:
		return 0, 0, pivotNone
	case !leftmost(m, p, part, s, scan.from, start, stop):
		return 0, 0, pivotAgain
	}
	// The earliest start reaches the literal, so if no match starts there, none has the literal.
	end, reached, ok := matchEnd[M](m.dfas[0], s, start, false)
	switch {
	case !ok:
		return 0, 0, pivotFailed
	case end < 0:
		scan.reached = reached
		return 0, 0, pivotNone
	}
	return start, end, pivotMatch
}

// leftmost reports whether no match can start between from and start, where one with a later literal could. Such a
// match takes the character before stop, where reading back stopped.
func leftmost[T Unit](m *Machine, p *Code, part *before, s []T, from, start, stop int) bool {
	if stop > from && !part.takes(value(s[stop-1])) {
		from = stop
	}
	return start == from || part.disjoint || part.code.Detached || p.Jumps && candidateIn(m, &p.First, s[:start], from) < 0
}
