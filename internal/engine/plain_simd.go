// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

//go:build amd64 && goexperiment.simd && !go1.28

package engine

import (
	"math/bits"
	"simd/archsimd"
)

// highBytes has the bits of two vectors' bytes that are the high bytes of units of two bytes.
const highBytes = 0xaaaaaaaaaaaaaaaa

// plainUnits returns how many units from pos are each a character. It may stop before the first that is not.
// Avoids decoding the units one by one, as most text has no unit that is part of a longer character.
func plainUnits[T Unit](s []T, pos, end int) int {
	b, width := unitBytesOf(s[pos:end])
	i := 0
	// Avoids a call for a run shorter than the vectors take, which the words cover.
	if archsimd.X86.AVX2() && len(b) >= pairBytes {
		i = plainVectors(b, width)
	}
	return (i + plainWords(b[i:], width)) / width
}

// plainVectors returns how many bytes from the start of b, read two vectors at a time, are units that are each a
// character. It stops at the first unit that can be part of a longer character, or where two vectors do not fit.
func plainVectors(b []byte, width int) int {
	// A unit that can be part of a longer character has the top bit of its high byte.
	high := ^uint64(0)
	if width > 1 {
		high = highBytes
	}
	i := 0
	for ; i+pairBytes <= len(b); i += pairBytes {
		// Avoids taking the bits of each vector, as most text has no unit that can be part of a longer character.
		if topBits(load(b, i).Or(load(b, i+vectorBytes))) == 0 {
			continue
		}
		if tops := (uint64(topBits(load(b, i))) | uint64(topBits(load(b, i+vectorBytes)))<<vectorBytes) & high; tops != 0 {
			i += bits.TrailingZeros64(tops) &^ (width - 1)
			break
		}
	}
	// Keeps the code that follows from paying for the upper halves of the vector registers.
	archsimd.ClearAVXUpperBits()
	return i
}
