// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

//go:build amd64 && goexperiment.simd && go1.27 && !go1.28

package engine

import (
	"math/bits"
	"simd/archsimd"
)

func findPrintIn(b []byte, from int, f *fingerprint, width int) int {
	last := len(b) - vectorBytes - f.reach()
	// The tables of the offsets beyond f.bytes let every byte through, so that each vector takes the same steps.
	first, second, third := f.offsets[0], f.offsets[1], f.offsets[2]
	lo0, hi0 := archsimd.LoadUint8x32Array(&f.lo[0]), archsimd.LoadUint8x32Array(&f.hi[0])
	lo1, hi1 := archsimd.LoadUint8x32Array(&f.lo[1]), archsimd.LoadUint8x32Array(&f.hi[1])
	lo2, hi2 := archsimd.LoadUint8x32Array(&f.lo[2]), archsimd.LoadUint8x32Array(&f.hi[2])
	low := archsimd.BroadcastUint8x32(halfValues - 1)
	for i := from; ; i += vectorBytes {
		// The bytes of the last vector before i have been looked at.
		skip := 0
		if i > last {
			if i >= last+vectorBytes {
				return -1
			}
			skip, i = i-last, last
		}
		passed := printLookup(load(b, i+first), lo0, hi0, low).
			And(printLookup(load(b, i+second), lo1, hi1, low)).
			And(printLookup(load(b, i+third), lo2, hi2, low))
		hits := ^passed.Equal(archsimd.Uint8x32{}).ToBits()
		if width > 1 {
			hits &= unitStarts << (i & 1)
		}
		if hits >>= skip; hits != 0 {
			return i + skip + bits.TrailingZeros32(hits)
		}
		if skip > 0 {
			return -1
		}
	}
}

func printLookup(v, lo, hi, low archsimd.Uint8x32) archsimd.Uint8x32 {
	halves := v.ReshapeToUint16s().ShiftAllRight(halfBits).ReshapeToUint8s().And(low)
	return lo.PermuteOrZeroGrouped(v.And(low).BitsToInt8()).And(hi.PermuteOrZeroGrouped(halves.BitsToInt8()))
}
