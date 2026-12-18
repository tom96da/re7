// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"slices"
	"strings"
	"sync/atomic"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

// encodings is the prefix as it is in Latin-1 and in UTF-16.
type encodings struct {
	narrow   string // As Latin-1.
	narrowOK bool   // False if no Latin-1 text can have the prefix.
	wide     []uint16
}

func encode(literal string, cache *atomic.Pointer[encodings]) *encodings {
	if known := cache.Load(); known != nil {
		return known
	}
	forms := &encodings{narrowOK: true}
	var narrow []byte
	for _, r := range literal {
		if r > 0xff { //nolint:mnd // what a byte holds
			forms.narrowOK = false
		} else {
			narrow = append(narrow, byte(r)) //nolint:gosec // r is at most 0xff
		}
		forms.wide = utf16.AppendRune(forms.wide, r)
	}
	forms.narrow = string(narrow)
	cache.CompareAndSwap(nil, forms)
	return cache.Load()
}

// skipTo returns where the prefix first starts at pos or later, and its length in units, or -1 if nowhere.
func skipTo[T Unit](m *Machine, p *Code, s []T, pos int) (int, int) {
	return indexOf(m, p.Prefix, &p.encoded, s, pos)
}

// scanWindow is how many units a look for a literal goes over before it calls the checkpoint.
const scanWindow = 1 << 18

// indexOf returns where literal first starts at pos or later, and its length in units, or -1 if nowhere. With a
// checkpoint it looks in windows, which each reach as far as a literal that starts in it can.
func indexOf[T Unit](m *Machine, literal string, cache *atomic.Pointer[encodings], s []T, pos int) (int, int) {
	if m.checkpoint == nil || len(s)-pos <= scanWindow {
		return indexIn(literal, cache, s, pos)
	}
	for {
		end := min(len(s), pos+scanWindow+len(literal))
		if at, length := indexIn(literal, cache, s[:end], pos); at >= 0 {
			return at, length
		}
		if end == len(s) {
			return -1, 0
		}
		pos += scanWindow
		m.checkpoint()
	}
}

func indexIn[T Unit](literal string, cache *atomic.Pointer[encodings], s []T, pos int) (int, int) {
	switch {
	case isUTF8[T]():
		return found(pos, strings.Index(text(s[pos:]), literal), len(literal))
	case isLatin1[T]():
		forms := encode(literal, cache)
		if !forms.narrowOK {
			return -1, 0
		}
		return found(pos, strings.Index(text(s[pos:]), forms.narrow), len(forms.narrow))
	}
	wide := encode(literal, cache).wide
	return found(pos, indexUnits(utf16Units(s[pos:]), wide), len(wide))
}

func found(pos, offset, length int) (int, int) {
	if offset < 0 {
		return -1, 0
	}
	return pos + offset, length
}

func text[T Unit](s []T) string {
	// Avoids copying the text to search it as a string.
	return unsafe.String((*byte)(unsafe.Pointer(unsafe.SliceData(s))), len(s)) //nolint:gosec // only read
}

func utf16Units[T Unit](s []T) []uint16 {
	return *(*[]uint16)(unsafe.Pointer(&s)) //nolint:gosec // the same layout, where T is UTF-16
}

func indexUnits(s, want []uint16) int {
	for from := 0; from+len(want) <= len(s); from++ {
		i := slices.Index(s[from:len(s)-len(want)+1], want[0])
		if i < 0 {
			return -1
		}
		from += i
		if slices.Equal(s[from:from+len(want)], want) {
			return from
		}
	}
	return -1
}

// searchPrefixed is for a program whose matches all start with its prefix.
func searchPrefixed[M mode, T Unit](p *Code, m *Machine, s []T, from int) bool {
	for pos := from; ; {
		if m.checkpoint != nil {
			m.count()
		}
		start, length := skipTo(m, p, s, pos)
		if start < 0 {
			return false
		}
		if p.Whole {
			m.caps[0], m.caps[1] = start, start+length
			return true
		}
		if run[M](m, p, s, start) {
			return true
		}
		if start >= len(s) {
			return false
		}
		_, w := next[M](s, start)
		pos = start + w
	}
}

// searchFirst is for a program whose matches start with one of a few units.
func searchFirst[M mode, T Unit](p *Code, m *Machine, s []T, from int) bool {
	dfa := p.DFA
	for pos, tries := from, 0; ; tries++ {
		if pos = candidateIn(m, &p.First, s, pos); pos < 0 {
			return false
		}
		// Avoids trying candidates that come so close that reading each character is cheaper, and gives the DFAs
		// one chance.
		if dfa && dense(from, pos, tries) {
			dfa = false
			if found, ok := searchDFA[M](p, m, s, pos); ok {
				return found
			}
		}
		if run[M](m, p, s, pos) {
			return true
		}
		_, w := next[M](s, pos)
		pos += w
	}
}

// dense tells whether the candidates found since from are so close, in units, that the DFAs should read the rest. It
// is true at most once in dfaAfter candidates.
func dense(from, pos, tries int) bool {
	return tries > 0 && tries%dfaAfter == 0 && pos-from < tries*denseGap
}

// denseGap is the mean distance between candidates, in units, below which a search gives the rest to the DFAs.
const denseGap = 8

const wordBits = 64

// candidateIn is candidate, which with a checkpoint looks in windows of scanWindow units and calls it between them.
func candidateIn[T Unit](m *Machine, first *[4]uint64, s []T, pos int) int {
	if m.checkpoint == nil || len(s)-pos <= scanWindow {
		return candidate(first, s, pos)
	}
	for {
		end := min(len(s), pos+scanWindow)
		if at := candidate(first, s[:end], pos); at >= 0 {
			return at
		}
		if end == len(s) {
			return -1
		}
		pos = end
		m.checkpoint()
	}
}

// candidate returns the first position at or after pos where a match can start, or -1 if nowhere.
// A match is not empty, so there is none at the end.
func candidate[T Unit](first *[4]uint64, s []T, pos int) int {
	for ; pos < len(s); pos++ {
		// A unit that is not a byte, or that begins a character of UTF-8, may start a match.
		if r := value(s[pos]); r >= utf8.RuneSelf && (isUTF8[T]() || r > 0xff) || first[r/wordBits]&(1<<(r%wordBits)) != 0 {
			return pos
		}
	}
	return -1
}
