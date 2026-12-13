// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

//go:build amd64 && goexperiment.simd && go1.27 && !go1.28

package engine

import (
	"simd/archsimd"
	"unsafe"
)

// load reads the vector at i, where b has at least vectorBytes bytes from i on.
func load(b []byte, i int) archsimd.Uint8x32 {
	// Avoids the checks of the bounds in loops whose conditions keep i within them.
	return archsimd.LoadUint8x32Array(
		(*[vectorBytes]byte)(unsafe.Add(unsafe.Pointer(unsafe.SliceData(b)), i)), //nolint:gosec // within b
	)
}

// unitHits returns the bits of the bytes of v where a unit starts that is one of x, y and z.
func unitHits(v archsimd.Uint8x32, x, y, z, ones archsimd.Uint16x16) uint32 {
	units := v.ReshapeToUint16s()
	return topBits(ones.Masked(units.Equal(x).Or(units.Equal(y)).Or(units.Equal(z))).ReshapeToUint8s()) & unitStarts
}

func topBits(v archsimd.Uint8x32) uint32 {
	return v.BitsToInt8().Less(archsimd.Int8x32{}).ToBits()
}
