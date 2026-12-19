// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

//go:build !amd64 || !goexperiment.simd || go1.28

package engine

// seek returns where the first needle at pos or later is, or the end of s.
func seek[T Unit](s []T, pos int, n *needles) int {
	return seekIndexed(s, pos, n)
}

// seekHinted is seek that begins with a window of window units.
func seekHinted[T Unit](s []T, pos int, n *needles, window int) int {
	return seekIndexedFrom(s, pos, n, window)
}

// seekBack returns where the last needle before pos and at from or later is, or -1.
func seekBack[T Unit](s []T, from, pos int, n *needles) int {
	return seekBackRead(s, from, pos, n)
}
