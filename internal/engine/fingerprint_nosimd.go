// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

//go:build !amd64 || !goexperiment.simd || go1.28

package engine

// leftmostStart returns -1 if no needle starts at pos or later.
func leftmostStart[T Unit](auto *automaton, s []T, pos int) int {
	return leftmostRead(auto, s, pos)
}

type fingerprint struct{}

// fingerprintIfUsed returns the fingerprint of the needles of b, or nil where the search does not look one up.
func fingerprintIfUsed(*builder) *fingerprint {
	return nil
}
