// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

// Package unit reads UTF-8 as the UTF-16 code units of the same text.
package unit

import (
	"unicode/utf16"
	"unicode/utf8"
)

// half is the width of each surrogate of a character that takes four bytes.
const half = utf8.UTFMax / 2

// DecodeLast returns the code unit that ends at pos, which is not 0, and its width, and pos may be halfway into
// a character of 4 bytes.
func DecodeLast(s []byte, pos int) (rune, int) {
	if pos >= half {
		if r, width := utf8.DecodeRune(s[pos-half:]); width == utf8.UTFMax {
			high, _ := utf16.EncodeRune(r)
			return high, half
		}
	}
	r, width := utf8.DecodeLastRune(s[:pos])
	if width == utf8.UTFMax {
		_, low := utf16.EncodeRune(r)
		return low, half
	}
	return r, width
}

// Decode returns the code unit at pos and its width, and pos may be halfway into a character of 4 bytes.
func Decode(s []byte, pos int) (rune, int) {
	r, width := utf8.DecodeRune(s[pos:])
	if width == utf8.UTFMax {
		high, _ := utf16.EncodeRune(r)
		return high, half
	}
	if r == utf8.RuneError && width == 1 && pos >= half {
		if whole, size := utf8.DecodeRune(s[pos-half:]); size == utf8.UTFMax {
			_, low := utf16.EncodeRune(whole)
			return low, half
		}
	}
	return r, width
}
