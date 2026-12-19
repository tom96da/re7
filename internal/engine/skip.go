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
		return indexIn(m, literal, cache, s, pos)
	}
	for {
		end := min(len(s), pos+scanWindow+len(literal))
		if at, length := indexIn(m, literal, cache, s[:end], pos); at >= 0 {
			return at, length
		}
		if end == len(s) {
			return -1, 0
		}
		pos += scanWindow
		m.checkpoint()
	}
}

func indexIn[T Unit](m *Machine, literal string, cache *atomic.Pointer[encodings], s []T, pos int) (int, int) {
	var hay, needle string
	switch {
	case isUTF8[T]():
		hay, needle = text(s[pos:]), literal
	case isLatin1[T]():
		forms := encode(literal, cache)
		if !forms.narrowOK {
			return -1, 0
		}
		hay, needle = text(s[pos:]), forms.narrow
	default:
		wide := encode(literal, cache).wide
		return found(pos, indexUnits(utf16Units(s[pos:]), wide), len(wide))
	}
	// Avoids a call to look at the text for a literal of a byte, and for one in a text that is not long, where Index is
	// all that is done.
	if len(needle) > 1 && (len(hay) > headUnits || m.bytes.text == keyOf(s)) {
		return found(pos, m.bytes.index(hay, needle, keyOf(s)), len(needle))
	}
	return found(pos, strings.Index(hay, needle), len(needle))
}

// textKey tells a text by where it is and how long it is, which is enough for a choice that only makes a search
// quicker, as a text that is taken for another by it is found out by the search, and it holds nothing that keeps it.
type textKey struct {
	at     uintptr
	length int
}

func keyOf[T Unit](s []T) textKey {
	return textKey{at: uintptr(unsafe.Pointer(unsafe.SliceData(s))), length: len(s)} //nolint:gosec // only an address
}

// byteChoice is the byte of a literal that a search of one text looks for, which is not the first where that is common
// in the text. It is made by the first search that has gone through headUnits without finding the literal, from the
// last sampleUnits of them, and given up where the byte is found to be common.
type byteChoice struct {
	literal string
	place   int
	text    textKey // The text that it was chosen for.
}

// A search looks through headUnits as they are, and counts the bytes of the literal in the last sampleUnits of them.
// The first byte is common where it is one in commonOneIn, and another is looked for if it is one in rareOneIn or
// fewer and rarerBy times rarer. A look for it is given up when missedIn units hold missedHits finds that are not the
// literal.
const (
	headUnits   = 4096
	sampleUnits = 1024
	commonOneIn = 64
	rareOneIn   = 256
	rarerBy     = 4
	missedHits  = 16
	missedIn    = missedHits * 64
)

// index is strings.Index for a needle of two bytes or more, which looks for the least common byte of the needle in a
// long text where its first byte is common.
func (c *byteChoice) index(hay, needle string, text textKey) int {
	if c.text == text && sameLiteral(c.literal, needle) {
		return c.indexChosen(hay, needle)
	}
	// Avoids looking at the text for a literal that is among its first units, as most are.
	head := min(len(hay), headUnits+len(needle)-1)
	if at := strings.Index(hay[:head], needle); at >= 0 || len(hay) <= headUnits {
		return at
	}
	*c = byteChoice{literal: needle, place: leastCommon(hay[headUnits-sampleUnits:headUnits], needle), text: text}
	if at := c.indexChosen(hay[headUnits:], needle); at >= 0 {
		return headUnits + at
	}
	return -1
}

func (c *byteChoice) indexChosen(hay, needle string) int {
	if c.place == 0 {
		return strings.Index(hay, needle)
	}
	found, resume := indexByByte(hay, needle, c.place)
	if resume < 0 {
		return found
	}
	// Avoids looking for a byte that is not rare in this part of the text, where Index does better.
	c.place = 0
	if rest := strings.Index(hay[resume:], needle); rest >= 0 {
		return resume + rest
	}
	return -1
}

// indexByByte looks for the byte of needle that is at place, and where that byte is found missedHits times within
// missedIn units without the needle around it, returns where to go on with another search as its second result.
func indexByByte(hay, needle string, place int) (int, int) {
	if len(hay) < len(needle) {
		return -1, -1
	}
	b := needle[place]
	misses, since := 0, place
	for i := place; ; {
		j := strings.IndexByte(hay[i:], b)
		if j < 0 {
			return -1, -1
		}
		start := i + j - place
		if start+len(needle) > len(hay) {
			return -1, -1
		}
		if hay[start:start+len(needle)] == needle {
			return start, -1
		}
		i += j + 1
		misses++
		if misses < missedHits {
			continue
		}
		if i-since < missedIn {
			return -1, start + 1
		}
		misses, since = 0, i
	}
}

// sameLiteral reports whether two strings are one literal, by where it is held.
func sameLiteral(a, b string) bool {
	return len(a) == len(b) && unsafe.StringData(a) == unsafe.StringData(b) //nolint:gosec // only compares addresses
}

// leastCommon returns where in needle the byte that is least common in sample is, or 0 if the first byte is not
// common or none is rare enough.
func leastCommon(sample, needle string) int {
	first := strings.Count(sample, needle[:1])
	if first*commonOneIn < len(sample) {
		return 0
	}
	where, fewest := 0, first
	for i := 1; i < len(needle); i++ {
		if strings.IndexByte(needle[:i], needle[i]) >= 0 {
			continue
		}
		if n := strings.Count(sample, needle[i:i+1]); n < fewest {
			where, fewest = i, n
		}
	}
	if fewest*rarerBy >= first || fewest*rareOneIn > len(sample) {
		return 0
	}
	return where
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
