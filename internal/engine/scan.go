// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"bytes"
	"encoding/binary"
	"unicode/utf8"
	"unsafe"
)

// ahead takes the steps from pos that are known and lead to no end, and returns where it stopped.
// It need not keep the states within their bound, as it makes none and a step before it has done so.
func ahead[M mode, T Unit](machine *dfa, s []T, pos, id, end, steps int) (int, int, int, int) {
	reading := readingOf[M, T]()
	for {
		current := &machine.states[id]
		if n := current.needlesIn(reading); n != nil {
			at := seek(s, pos, n)
			return at, id, end, steps + count[M](s, pos, at)
		}
		var to int
		if pos, to, end, steps = known(machine, current.next, s, pos, id, end, steps); to < 0 {
			return pos, id, end, steps
		}
		id = to
	}
}

// known takes the steps from pos while they stay in the state, and returns the state it goes to, or -1 if it stopped.
func known[T Unit](d *dfa, table []int, s []T, pos, id, end, steps int) (int, int, int, int) {
	for ; pos < len(s); pos++ {
		u := value(s[pos])
		// Avoids decoding, as a unit below the limit is a character of its own.
		if u >= oneUnitLimit[T]() {
			break
		}
		class := d.byte[u&(pageSize-1)]
		if class >= len(table) {
			break
		}
		// An unknown transition has every flag.
		t := table[class]
		if t&stepDead != 0 {
			break
		}
		if t&stepMatched != 0 {
			end = pos
		}
		steps++
		if t>>stepBits != id {
			return pos + 1, t >> stepBits, end, steps
		}
	}
	return pos, -1, end, steps
}

// back takes the steps back from pos that are known and lead to no end, and returns where it stopped.
func back[M mode, T Unit](machine *dfa, s []T, from, pos, id, start, steps int) (int, int, int, int) {
	reading := readingOf[M, T]()
	for pos > from {
		current := &machine.states[id]
		if n := current.needlesIn(reading); n != nil {
			at := from
			if found := seekBack(s, from, pos, n); found >= 0 {
				_, w := next[M](s, found)
				at = found + w
			}
			return at, id, start, steps + count[M](s, at, pos)
		}
		var to int
		if pos, to, start, steps = knownBack(machine, current.next, s, from, pos, id, start, steps); to < 0 {
			break
		}
		id = to
	}
	return pos, id, start, steps
}

func knownBack[T Unit](d *dfa, table []int, s []T, from, pos, id, start, steps int) (int, int, int, int) {
	for ; pos > from; pos-- {
		u := value(s[pos-1])
		if u >= oneUnitLimit[T]() {
			break
		}
		class := d.byte[u&(pageSize-1)]
		if class >= len(table) {
			break
		}
		t := table[class]
		if t&stepDead != 0 {
			break
		}
		if t&stepMatched != 0 {
			start = pos
		}
		steps++
		if t>>stepBits != id {
			return pos - 1, t >> stepBits, start, steps
		}
	}
	return pos, -1, start, steps
}

// oneUnitLimit is the least unit that can be part of a longer character or is beyond the byte table.
func oneUnitLimit[T Unit]() rune {
	if isUTF8[T]() {
		return utf8.RuneSelf
	}
	return pageSize
}

// seek returns where the first needle at pos or later is, or the end of s.
func seek[T Unit](s []T, pos int, n *needles) int {
	if pos >= len(s) || n.n == 0 {
		return len(s)
	}
	if isUTF16[T]() {
		return pos + seekIn(asUnits(s[pos:]), n, indexUnit)
	}
	return pos + seekIn(utf8Bytes(s[pos:]), n, indexByte)
}

// Keeps a search for more than one needle from reading far for one needle while another is near, as it looks for
// them in windows that grow while none is found.
const (
	firstWindow = 64
	lastWindow  = 4096
)

func seekIn[E byte | uint16](s []E, n *needles, index func([]E, uint16) int) int {
	if n.n == 1 {
		if at := index(s, n.units[0]); at >= 0 {
			return at
		}
		return len(s)
	}
	window := firstWindow
	for pos := 0; pos < len(s); {
		part := s[pos:min(pos+window, len(s))]
		hit := len(part)
		for _, want := range n.units[:n.n] {
			if at := index(part[:hit], want); at >= 0 {
				hit = at
			}
		}
		if hit < len(part) {
			return pos + hit
		}
		pos += len(part)
		window = min(window+window, lastWindow)
	}
	return len(s)
}

func indexByte(s []byte, want uint16) int {
	return bytes.IndexByte(s, byte(want)) //nolint:gosec // a needle of a byte reading is at most 0xff
}

// indexUnit looks for a byte of want among the bytes of s, which is quicker than reading the units one by one.
func indexUnit(s []uint16, want uint16) int {
	b := bytesOf(s)
	// Avoids a zero byte, which most units of most text have.
	c := byte(want & (1<<bitsPerByte - 1))
	if c == 0 {
		c = byte(want >> bitsPerByte)
	}
	for from := 0; from < len(b); {
		at := bytes.IndexByte(b[from:], c)
		if at < 0 {
			return -1
		}
		i := (from + at) / unitBytes
		if s[i] == want {
			return i
		}
		from = (i + 1) * unitBytes
	}
	return -1
}

// seekBack returns where the last needle before pos and at from or later is, or -1.
func seekBack[T Unit](s []T, from, pos int, n *needles) int {
	if n.n == 0 {
		return -1
	}
	a, b, c := T(n.units[0]), T(n.units[min(1, n.n-1)]), T(n.units[n.n-1])
	for i := pos - 1; i >= from; i-- {
		if u := s[i]; u == a || u == b || u == c {
			return i
		}
	}
	return -1
}

const unitBytes = 2

func bytesOf(s []uint16) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(s))), len(s)*unitBytes) //nolint:gosec // the same memory
}

// asUnits is for UTF-16.
func asUnits[T Unit](s []T) []uint16 {
	return *(*[]uint16)(unsafe.Pointer(&s)) //nolint:gosec // the same layout
}

// asciiWord holds the bit above ASCII of each byte of a word, and bmpWord the top bit of each unit of UTF-16, which
// every surrogate has.
const (
	asciiWord = 0x8080808080808080
	bmpWord   = 0x8000800080008000
)

const wordBytes = 8

// plainBytes is how many bytes are tested at once for a unit that can be part of a longer character.
const plainBytes = 4 * wordBytes

// count returns how many characters there are from pos to end, where characters start.
func count[M mode, T Unit](s []T, pos, end int) int {
	if isLatin1[T]() || isUTF16[T]() && inUnits[M]() {
		return end - pos
	}
	n := 0
	for pos < end {
		plain := plainUnits(s, pos, end)
		pos += plain
		n += plain
		if pos >= end {
			break
		}
		if u := value(s[pos]); u < utf8.RuneSelf || isUTF16[T]() && u < surrogateMin {
			pos++
			n++
			continue
		}
		_, w := next[M](s, pos)
		pos += w
		n++
	}
	return n
}

// plainUnits returns how many units from pos are each a character, a run of plainBytes at a time.
// Avoids decoding the units one by one, as most text has no unit that is part of a longer character.
func plainUnits[T Unit](s []T, pos, end int) int {
	b, mask, width := utf8Bytes(s), uint64(asciiWord), 1
	if isUTF16[T]() {
		b, mask, width = bytesOf(asUnits(s)), bmpWord, unitBytes
	}
	from := pos
	for at := pos * width; pos+plainBytes/width <= end && plainRun(b[at:at+plainBytes], mask); at += plainBytes {
		pos += plainBytes / width
	}
	return pos - from
}

// plainRun reports whether no word of b has a bit of mask.
func plainRun(b []byte, mask uint64) bool {
	_ = b[plainBytes-1]
	return (binary.NativeEndian.Uint64(b)|binary.NativeEndian.Uint64(b[wordBytes:])|
		binary.NativeEndian.Uint64(b[2*wordBytes:])|binary.NativeEndian.Uint64(b[3*wordBytes:]))&mask == 0
}
