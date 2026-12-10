// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"unicode/utf16"
	"unicode/utf8"
)

// searchInner is for a program with an Inner. It looks for the literal and tries the starts before it, from left to
// right, so the match that it finds is the leftmost one.
func searchInner[M mode, T Unit](p *Code, m *Machine, s []T, from int) bool {
	inner := p.Inner
	for pos := from; ; {
		if pos+inner.Min > len(s) {
			return false
		}
		found, _ := indexOf(inner.Literal, &inner.encoded, s, pos+inner.Min)
		if found < 0 {
			return false
		}
		last := found - inner.Min
		start, aligned := align[M](s, earliest[M](p, s, pos, found))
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

func earliest[M mode, T Unit](p *Code, s []T, pos, found int) int {
	inner := p.Inner
	switch {
	case inner.Max >= 0:
		return max(pos, found-inner.Max*maxWidth[M, T]())
	case inner.Run != AnyRun:
		return takenBefore[M](&p.Sets[inner.Run], s, pos, found)
	}
	return pos
}

func tryStarts[M mode, T Unit](p *Code, m *Machine, s []T, start, last int) bool {
	for start <= last {
		// Avoids a try at a position that no match can start with.
		if p.Jumps {
			if start = candidate(&p.First, s, start); start < 0 || start > last {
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
