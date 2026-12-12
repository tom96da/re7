// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"bytes"
	"encoding/binary"
	"unicode/utf8"
	"unsafe"
)

// A skip that covers fewer than nearSkip units is short, and shortRun of them in a row make the search take steps for
// holdUnits units before it skips again. Each hold that follows another without a long skip between is twice as long,
// up to maxHold.
const (
	nearSkip  = 16
	shortRun  = 4
	holdUnits = 256
	maxHold   = 1 << 16
)

// skipped notes how far a skip went, and returns for how many units the next skip is held, which is 0 unless there
// are shortRun short ones in a row.
func (d *dfa) skipped(covered int) int {
	if covered >= nearSkip {
		d.shorts, d.holdLen = 0, holdUnits
		return 0
	}
	d.shorts++
	if d.shorts < shortRun {
		return 0
	}
	held := d.holdLen
	d.shorts, d.holdLen = 0, min(held<<1, maxHold)
	return held
}

// skipAhead takes the skip of ahead from pos, and holds the next one in text where the skips are short.
func skipAhead[M mode, T Unit](machine *dfa, s []T, pos, id, end, steps int) (int, int, int, int) {
	from := pos
	pos, id, end, steps = ahead[M](machine, s, pos, id, end, steps)
	if n := machine.skipped(pos - from); n > 0 {
		machine.hold = pos + n
	}
	return pos, id, end, steps
}

// skipBack takes the skip of back from pos, and holds the next one in text where the skips are short.
func skipBack[M mode, T Unit](machine *dfa, s []T, from, pos, id, start, steps int) (int, int, int, int) {
	beyond := pos
	pos, id, start, steps = back[M](machine, s, from, pos, id, start, steps)
	if n := machine.skipped(beyond - pos); n > 0 {
		machine.hold = pos - n
	}
	return pos, id, start, steps
}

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
		var more bool
		if pos, id, end, steps, more = known(machine, current.next, s, pos, id, end, steps); !more {
			return pos, id, end, steps
		}
	}
}

// known takes the steps from pos while they stay in the state, and returns the state it goes to, or -1 if it stopped.
func known[T Unit](machine *dfa, table []int, s []T, pos, id, end, steps int) (int, int, int, int, bool) {
	for ; pos < len(s); pos++ {
		u := value(s[pos])
		// Avoids decoding, as a unit below the limit is a character of its own.
		if u >= oneUnitLimit[T]() {
			break
		}
		class := machine.byte[u&(pageSize-1)]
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
		if to := t >> stepBits; to != id {
			id = to
			// Avoids leaving for a state that has no needles, as the call and its checks cost more than the step.
			if machine.states[id].accel != nil {
				return pos + 1, id, end, steps, true
			}
			table = machine.states[id].next
		}
	}
	return pos, id, end, steps, false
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
		var more bool
		if pos, id, start, steps, more = knownBack(machine, current.next, s, from, pos, id, start, steps); !more {
			break
		}
	}
	return pos, id, start, steps
}

func knownBack[T Unit](machine *dfa, table []int, s []T, from, pos, id, start, steps int) (int, int, int, int, bool) {
	for ; pos > from; pos-- {
		u := value(s[pos-1])
		if u >= oneUnitLimit[T]() {
			break
		}
		class := machine.byte[u&(pageSize-1)]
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
		if to := t >> stepBits; to != id {
			id = to
			if machine.states[id].accel != nil {
				return pos - 1, id, start, steps, true
			}
			table = machine.states[id].next
		}
	}
	return pos, id, start, steps, false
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
