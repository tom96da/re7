// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

//go:build amd64 && goexperiment.simd && !go1.28

package engine

import (
	"math/bits"
	"simd/archsimd"
)

const pairBytes = 2 * vectorBytes

// unitStarts has the bits of a vector's bytes where units of two bytes start, if the vector starts where one does.
const unitStarts = 0x55555555

// seekHinted is seek, which has no windows to begin with.
func seekHinted[T Unit](s []T, pos int, n *needles, _ int) int { return seek(s, pos, n) }

// seek returns where the first needle at pos or later is, or the end of s.
func seek[T Unit](s []T, pos int, n *needles) int {
	if !archsimd.X86.AVX2() || pos >= len(s) || n.n == 0 {
		return seekIndexed(s, pos, n)
	}
	b, width := unitBytesOf(s[pos:])
	var found int
	switch {
	case len(b) < vectorBytes:
		return seekIndexed(s, pos, n)
	// Avoids a vector search for one byte, which the search for a byte of the standard library does as well.
	case n.n == 1 && width == 1:
		return seekIndexed(s, pos, n)
	case width == 1:
		found = firstByte(b, n)
	default:
		found = firstUnit(b, n)
	}
	// Keeps the code that follows from paying for the upper halves of the vector registers.
	archsimd.ClearAVXUpperBits()
	if found < 0 {
		return len(s)
	}
	return pos + found/width
}

// seekBack returns where the last needle before pos and at from or later is, or -1.
func seekBack[T Unit](s []T, from, pos int, n *needles) int {
	if !archsimd.X86.AVX2() || n.n == 0 {
		return seekBackRead(s, from, pos, n)
	}
	b, width := unitBytesOf(s[from:pos])
	var found int
	switch {
	case len(b) < vectorBytes:
		return seekBackRead(s, from, pos, n)
	case width == 1:
		found = lastByte(b, n)
	default:
		found = lastUnit(b, n)
	}
	// Keeps the code that follows from paying for the upper halves of the vector registers.
	archsimd.ClearAVXUpperBits()
	if found < 0 {
		return -1
	}
	return from + found/width
}

// firstByte returns the index of the first byte of b that is a needle of n, or -1.
func firstByte(b []byte, n *needles) int {
	one, two, three := byteVectors(n)
	i := 0
	// Avoids a test and a branch for each vector, as most of the text has no needle.
	for ; i+pairBytes <= len(b); i += pairBytes {
		first := byteHits(load(b, i), one, two, three)
		second := byteHits(load(b, i+vectorBytes), one, two, three)
		if first.Or(second).ToBits() != 0 {
			return i + bits.TrailingZeros64(uint64(first.ToBits())|uint64(second.ToBits())<<vectorBytes)
		}
	}
	for i < len(b) {
		// The last vector can start before i, at bytes that have been looked at.
		from := min(i, len(b)-vectorBytes)
		if hits := byteHits(load(b, from), one, two, three).ToBits() >> (i - from); hits != 0 {
			return i + bits.TrailingZeros32(hits)
		}
		i = from + vectorBytes
	}
	return -1
}

// firstUnit returns the index of the byte of b where the first unit of two bytes that is a needle of n starts, or -1.
func firstUnit(b []byte, n *needles) int {
	one, two, three := unitVectors(n)
	ones := archsimd.BroadcastUint16x16(bmpMax)
	i := 0
	for ; i+pairBytes <= len(b); i += pairBytes {
		hits := uint64(unitHits(load(b, i), one, two, three, ones)) |
			uint64(unitHits(load(b, i+vectorBytes), one, two, three, ones))<<vectorBytes
		if hits != 0 {
			return i + bits.TrailingZeros64(hits)
		}
	}
	for i < len(b) {
		from := min(i, len(b)-vectorBytes)
		if hits := unitHits(load(b, from), one, two, three, ones) >> (i - from); hits != 0 {
			return i + bits.TrailingZeros32(hits)
		}
		i = from + vectorBytes
	}
	return -1
}

// lastByte returns the index of the last byte of b that is a needle of n, or -1.
func lastByte(b []byte, n *needles) int {
	one, two, three := byteVectors(n)
	end := len(b)
	for ; end >= pairBytes; end -= pairBytes {
		first := byteHits(load(b, end-pairBytes), one, two, three)
		second := byteHits(load(b, end-vectorBytes), one, two, three)
		if first.Or(second).ToBits() != 0 {
			return end - bits.LeadingZeros64(uint64(first.ToBits())|uint64(second.ToBits())<<vectorBytes) - 1
		}
	}
	for end > 0 {
		// The first vector can end after end, at bytes that have been looked at.
		to := max(end, vectorBytes)
		if hits := byteHits(load(b, to-vectorBytes), one, two, three).ToBits() << (to - end); hits != 0 {
			return end - bits.LeadingZeros32(hits) - 1
		}
		end = to - vectorBytes
	}
	return -1
}

// lastUnit returns the index of the byte of b where the last unit of two bytes that is a needle of n starts, or -1.
func lastUnit(b []byte, n *needles) int {
	one, two, three := unitVectors(n)
	ones := archsimd.BroadcastUint16x16(bmpMax)
	end := len(b)
	for ; end >= pairBytes; end -= pairBytes {
		hits := uint64(unitHits(load(b, end-pairBytes), one, two, three, ones)) |
			uint64(unitHits(load(b, end-vectorBytes), one, two, three, ones))<<vectorBytes
		if hits != 0 {
			return end - bits.LeadingZeros64(hits) - 1
		}
	}
	for end > 0 {
		to := max(end, vectorBytes)
		if hits := unitHits(load(b, to-vectorBytes), one, two, three, ones) << (to - end); hits != 0 {
			return end - bits.LeadingZeros32(hits) - 1
		}
		end = to - vectorBytes
	}
	return -1
}

func byteVectors(n *needles) (archsimd.Uint8x32, archsimd.Uint8x32, archsimd.Uint8x32) {
	x, y, z := n.units[0], n.units[min(1, n.n-1)], n.units[n.n-1]
	//nolint:gosec // a needle of a byte reading is at most 0xff
	return archsimd.BroadcastUint8x32(byte(x)), archsimd.BroadcastUint8x32(byte(y)), archsimd.BroadcastUint8x32(byte(z))
}

func unitVectors(n *needles) (archsimd.Uint16x16, archsimd.Uint16x16, archsimd.Uint16x16) {
	x, y, z := n.units[0], n.units[min(1, n.n-1)], n.units[n.n-1]
	return archsimd.BroadcastUint16x16(x), archsimd.BroadcastUint16x16(y), archsimd.BroadcastUint16x16(z)
}

func byteHits(v, x, y, z archsimd.Uint8x32) archsimd.Mask8x32 {
	return v.Equal(x).Or(v.Equal(y)).Or(v.Equal(z))
}
