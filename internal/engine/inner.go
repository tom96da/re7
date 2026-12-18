// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"unicode/utf16"
	"unicode/utf8"
)

// searchInner is for a program with Inners. It looks for the literals and tries the starts before the first of them,
// from left to right, so the match that it finds is the leftmost one.
func searchInner[M mode, T Unit](p *Code, m *Machine, s []T, from int) bool {
	look := &m.literals
	// Keeps where the literals are for the searches that follow in the same text, as finding each match again would
	// look through the text again for the literals that are rare.
	if !look.ready {
		look.ready = true
		for i := range p.Plan.Inners {
			look.found[i] = unsearched
		}
	}
	for pos := from; ; {
		if m.checkpoint != nil {
			m.count()
		}
		first, last, ok := nearest[M](m, look, p, s, pos)
		if !ok {
			return false
		}
		start, aligned := align[M](s, first)
		if !aligned {
			// Avoids guessing where characters begin in text that is not valid.
			return searchPositions[M](p, m, s, pos)
		}
		if tryStarts[M](p, m, s, start, last) {
			return true
		}
		pos = max(pos, last+1)
	}
}

// lookout is where each literal is next found, and where a match with it can start at the earliest.
type lookout struct {
	found, first [MaxInners]int
	ready        bool // The positions are of the text being searched.
}

// nearest returns the starts that the literal whose matches can start first allows, and false if no literal is left.
func nearest[M mode, T Unit](m *Machine, look *lookout, p *Code, s []T, pos int) (int, int, bool) {
	first, last, ok := 0, 0, false
	for i := range p.Plan.Inners {
		inner := &p.Plan.Inners[i]
		// Avoids looking again for a literal that is found beyond where the search is.
		if look.found[i] == unsearched || look.found[i] >= 0 && look.found[i] < pos+inner.Min {
			look.found[i] = locate(m, inner, s, pos)
			if look.found[i] >= 0 {
				look.first[i] = earliest[M](m, p, inner, s, pos, look.found[i])
			}
		}
		if at := look.found[i]; at >= 0 && (!ok || max(look.first[i], pos) < first) {
			first, last, ok = max(look.first[i], pos), at-inner.Min, true
		}
	}
	return first, last, ok
}

// unsearched is where a literal is before a search has looked for it.
const unsearched = -2

func locate[T Unit](m *Machine, inner *Inner, s []T, pos int) int {
	if pos+inner.Min > len(s) {
		return -1
	}
	at, _ := indexOf(m, inner.Literal, &inner.encoded, s, pos+inner.Min)
	return at
}

func earliest[M mode, T Unit](m *Machine, p *Code, inner *Inner, s []T, pos, found int) int {
	switch {
	case inner.Max >= 0:
		return max(pos, found-inner.Max*maxWidth[M, T]())
	case inner.Run != AnyRun:
		// Avoids reading back over the characters before a literal that no match can start before.
		if p.Jumps && candidateIn(m, &p.First, s[:found], pos) < 0 {
			return found
		}
		return max(pos, takenBefore[M](&p.Sets[inner.Run], s, pos, found)-inner.Before*maxWidth[M, T]())
	}
	return pos
}

func tryStarts[M mode, T Unit](p *Code, m *Machine, s []T, start, last int) bool {
	for start <= last {
		// Avoids a try at a position that no match can start with, and looks no further than the window.
		if p.Jumps {
			if start = candidateIn(m, &p.First, s[:last+1], start); start < 0 {
				return false
			}
		}
		if run[M](m, p, s, start) {
			return true
		}
		start += max(stepOver[M](s, start), 1)
	}
	return false
}

// takenBefore returns where the characters of set that end at end begin, no further back than pos.
func takenBefore[M mode, T Unit](set *Set, s []T, pos, end int) int {
	for end > pos {
		r, w := prev[M](s, end)
		if w == 0 || !set.Contains(r) {
			break
		}
		end -= w
	}
	return max(end, pos)
}

func stepOver[M mode, T Unit](s []T, pos int) int {
	_, w := next[M](s, pos)
	return w
}

func maxWidth[M mode, T Unit]() int {
	switch {
	case isUTF8[T]():
		return utf8Max
	case isUTF16[T]() && !inUnits[M]():
		return utf16Max
	}
	return 1
}

const (
	utf8Max  = 4
	utf16Max = 2
)

// align returns the first position at or after pos where a character begins, and false if that cannot be told.
func align[M mode, T Unit](s []T, pos int) (int, bool) {
	if pos >= len(s) {
		return pos, true
	}
	switch {
	case isUTF16[T]() && !inUnits[M]():
		// A high surrogate followed by a low one is one character.
		if pos > 0 && utf16.DecodeRune(value(s[pos-1]), value(s[pos])) != utf8.RuneError {
			return pos + 1, true
		}
	case isUTF8[T]() && isContinuation(s[pos]):
		return alignBytes[M](s, pos)
	}
	return pos, true
}

func alignBytes[M mode, T Unit](s []T, pos int) (int, bool) {
	// A byte that is no continuation begins a character, as text that is not valid does too.
	back := pos
	for back > 0 && isContinuation(s[back]) {
		if pos-back > utf8Max-2 {
			return pos, false
		}
		back--
	}
	for back < pos {
		back += max(stepOver[M](s, back), 1)
	}
	return back, true
}

func isContinuation[T Unit](u T) bool {
	// Only UTF-8 comes here, where a unit is a byte.
	return !utf8.RuneStart(byte(value(u))) //nolint:gosec // value is at most 0xff
}
