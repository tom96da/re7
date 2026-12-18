// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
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

// count counts units that were read, and calls the checkpoint when checkpointEvery of them have gone by.
func (d *dfa) count(units int) {
	if d.left -= max(units, 1); d.left <= 0 {
		d.left = checkpointEvery
		d.checkpoint()
	}
}

// useCheckpoint gives the DFAs that a search reads with the checkpoint of the search.
func (m *Machine) useCheckpoint(dfas ...*dfa) {
	for _, d := range dfas {
		d.checkpoint, d.left = m.checkpoint, checkpointEvery
	}
}

// skipAhead takes the skip of ahead from pos, and holds the next one in text where the skips are short.
func skipAhead[M mode, T Unit](machine *dfa, s []T, pos, id, end, steps int) (int, int, int, int) {
	from := pos
	pos, id, end, steps = ahead[M](machine, s, pos, id, end, steps)
	if n := machine.skipped(pos - from); n > 0 {
		machine.hold = pos + n
	}
	if machine.checkpoint != nil {
		machine.count(pos - machine.counted)
		machine.counted = pos
		// Avoids a hold that goes by more units than the checkpoint is called for.
		machine.hold = min(machine.hold, pos+checkpointEvery)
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
	if machine.checkpoint != nil {
		machine.count(machine.counted - pos)
		machine.counted = pos
		// Avoids a hold that goes by more units than the checkpoint is called for.
		machine.hold = max(machine.hold, pos-checkpointEvery)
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

const unitBytes = 2

func bytesOf(s []uint16) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(s))), len(s)*unitBytes) //nolint:gosec // the same memory
}

// unitBytesOf returns the bytes of s and how many of them each unit has.
func unitBytesOf[T Unit](s []T) ([]byte, int) {
	if isUTF16[T]() {
		return bytesOf(asUnits(s)), unitBytes
	}
	return utf8Bytes(s), 1
}

// asUnits is for UTF-16.
func asUnits[T Unit](s []T) []uint16 {
	return *(*[]uint16)(unsafe.Pointer(&s)) //nolint:gosec // the same layout
}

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
