// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

// The rows of a counted loop are one for each count, and can be too many for the table. Their failures are then kept
// by key, so that a search pays for the counts that it meets and not for those that the pattern allows.

const (
	// A slot is a key and a value.
	sparseSlotBits = 96
	firstSparse    = 1 << 10
)

// sparse is a map in open addressing from a key to a value that is not zero.
type sparse struct {
	keys   []uint64 // One more than the key, or zero for none.
	values []int32
	used   int
	room   int // The slots that the table may grow to.
}

// reset empties the table and lets it grow to room slots.
func (t *sparse) reset(room int) {
	// Avoids clearing at each reset the slots that only the largest search needed.
	if len(t.keys) > firstSparse {
		t.keys, t.values = t.keys[:firstSparse], t.values[:firstSparse]
	}
	clear(t.keys)
	t.used, t.room = 0, room
}

// slot returns where key is, or where it would go.
func (t *sparse) slot(key uint64) int {
	mask := len(t.keys) - 1
	i := int(mix(hashSeed, int(key))) & mask //nolint:gosec // only mixed
	for t.keys[i] != 0 && t.keys[i] != key+1 {
		i = (i + 1) & mask
	}
	return i
}

// get returns the value of key, or 0.
func (t *sparse) get(key uint64) int32 {
	if t.used == 0 {
		return 0
	}
	if i := t.slot(key); t.keys[i] != 0 {
		return t.values[i]
	}
	return 0
}

// set gives key a value, unless the table is full, which only lets the search try again what it has tried.
func (t *sparse) set(key uint64, value int32) {
	if growth*(t.used+1) > len(t.keys) && !t.grow() {
		return
	}
	i := t.slot(key)
	if t.keys[i] == 0 {
		t.keys[i] = key + 1
		t.used++
	}
	t.values[i] = value
}

// lower records under key that a failure holds from count on.
func (t *sparse) lower(key uint64, count int) {
	if least := t.get(key); least == 0 || int(least) > count+1 {
		t.set(key, int32(count+1)) //nolint:gosec // counts are below the limit of the parser
	}
}

func (t *sparse) grow() bool {
	size := max(firstSparse, growth*len(t.keys))
	if size > t.room {
		return false
	}
	keys, values := t.keys, t.values
	t.keys, t.values = make([]uint64, size), make([]int32, size)
	for i, key := range keys {
		if key != 0 {
			at := t.slot(key - 1)
			t.keys[at], t.values[at] = key, values[i]
		}
	}
	return true
}
