// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

//go:build !amd64 || !goexperiment.simd || go1.28

package engine

// plainUnits returns how many units from pos are each a character. It may stop before the first that is not.
// Avoids decoding the units one by one, as most text has no unit that is part of a longer character.
func plainUnits[T Unit](s []T, pos, end int) int {
	b, width := unitBytesOf(s[pos:end])
	return plainWords(b, width) / width
}
