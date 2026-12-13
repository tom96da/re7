// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import "encoding/binary"

// asciiWord holds the bit above ASCII of each byte of a word, and bmpWord the top bit of each unit of UTF-16, which
// every surrogate has.
const (
	asciiWord = 0x8080808080808080
	bmpWord   = 0x8000800080008000
)

const wordBytes = 8

// plainBytes is how many bytes are tested at once for a unit that can be part of a longer character.
const plainBytes = 4 * wordBytes

// plainWords returns how many bytes from the start of b, read a run of plainBytes at a time, are units that are each
// a character. It stops at the first run with a unit that can be part of a longer character.
// Avoids a call for a short run, as it is small enough to be inlined into its callers.
func plainWords(b []byte, width int) int {
	mask := uint64(asciiWord)
	if width > 1 {
		mask = bmpWord
	}
	n := 0
	// Avoids the checks of the bounds of each run, as a slice that is known to hold one needs none.
	for len(b) >= plainBytes && plainRun(b, mask) {
		b = b[plainBytes:]
		n += plainBytes
	}
	return n
}

// plainRun reports whether no word of b has a bit of mask.
func plainRun(b []byte, mask uint64) bool {
	_ = b[plainBytes-1]
	return (binary.NativeEndian.Uint64(b)|binary.NativeEndian.Uint64(b[wordBytes:])|
		binary.NativeEndian.Uint64(b[2*wordBytes:])|binary.NativeEndian.Uint64(b[3*wordBytes:]))&mask == 0
}
