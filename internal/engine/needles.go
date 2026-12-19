// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import "bytes"

// Keeps a search for more than one needle from reading far for one needle while another is near, as it looks for
// them in windows that grow while none is found.
const (
	firstWindow = 64
	lastWindow  = 4096
)

// seekIndexed returns where the first needle at pos or later is, or the end of s. It looks for each needle on its
// own.
func seekIndexed[T Unit](s []T, pos int, n *needles) int {
	return seekIndexedFrom(s, pos, n, firstWindow)
}

// seekIndexedFrom is seekIndexed with a first window of its own, which a search that has found needles at about that
// distance from one another gives to save the windows that are too short.
func seekIndexedFrom[T Unit](s []T, pos int, n *needles, window int) int {
	if pos >= len(s) || n.n == 0 {
		return len(s)
	}
	if n.n == 1 {
		if at := indexNeedle(s[pos:], n.units[0]); at >= 0 {
			return pos + at
		}
		return len(s)
	}
	for pos < len(s) {
		part := s[pos:min(pos+window, len(s))]
		hit := len(part)
		for _, want := range n.units[:n.n] {
			if at := indexNeedle(part[:hit], want); at >= 0 {
				hit = at
			}
		}
		if hit < len(part) {
			return pos + hit
		}
		pos += len(part)
		window = min(window+window, lastWindow)
	}
	return len(s)
}

func indexNeedle[T Unit](s []T, want uint16) int {
	if isUTF16[T]() {
		return indexUnit(asUnits(s), want)
	}
	return bytes.IndexByte(utf8Bytes(s), byte(want)) //nolint:gosec // a needle of a byte reading is at most 0xff
}

// indexUnit looks for a byte of want among the bytes of s, which is quicker than reading the units one by one.
func indexUnit(s []uint16, want uint16) int {
	b := bytesOf(s)
	// Avoids a zero byte, which most units of most text have.
	c := byte(want & (1<<bitsPerByte - 1))
	if c == 0 {
		c = byte(want >> bitsPerByte)
	}
	for from := 0; from < len(b); {
		at := bytes.IndexByte(b[from:], c)
		if at < 0 {
			return -1
		}
		i := (from + at) / unitBytes
		if s[i] == want {
			return i
		}
		from = (i + 1) * unitBytes
	}
	return -1
}

// seekBackRead returns where the last needle before pos and at from or later is, or -1. It reads the units one by
// one.
func seekBackRead[T Unit](s []T, from, pos int, n *needles) int {
	if n.n == 0 {
		return -1
	}
	a, b, c := T(n.units[0]), T(n.units[min(1, n.n-1)]), T(n.units[n.n-1])
	for i := pos - 1; i >= from; i-- {
		if u := s[i]; u == a || u == b || u == c {
			return i
		}
	}
	return -1
}
