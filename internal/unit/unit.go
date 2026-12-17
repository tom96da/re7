// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

// Package unit reads UTF-8 as the UTF-16 code units of the same text, and WTF-8 as its code points.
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

// WTF-8 writes a surrogate as the byte 0xed, a byte from 0xa0 to 0xbf, and a byte from 0x80 to 0xbf, of which the last
// two hold six bits each.
const (
	surrogateWidth = 3
	surrogateFirst = 0xed
	secondMin      = 0xa0
	secondMax      = 0xbf
	thirdMin       = 0x80
	sixBits        = 0x3f
	sixBitsShift   = 6
	surrogateBase  = 0xd000
)

// Surrogate reads the surrogate that WTF-8 writes at pos of s, which UTF-8 does not allow, and returns its width, or 0
// if there is none.
func Surrogate(s string, pos int) (rune, int) {
	if pos+surrogateWidth > len(s) || s[pos] != surrogateFirst {
		return 0, 0
	}
	second, third := s[pos+1], s[pos+2]
	if second < secondMin || second > secondMax || third < thirdMin || third > secondMax {
		return 0, 0
	}
	return surrogateBase | rune(second&sixBits)<<sixBitsShift | rune(third&sixBits), surrogateWidth
}

// CodePoint reads the code point at pos of s, which is WTF-8. A lead and a trail written one after the other are one
// code point, as their escapes in a pattern are.
func CodePoint(s string, pos int) (rune, int) {
	r, width := Surrogate(s, pos)
	if width == 0 {
		return utf8.DecodeRuneInString(s[pos:])
	}
	if low, size := Surrogate(s, pos+width); size > 0 {
		if joined := utf16.DecodeRune(r, low); joined != utf8.RuneError {
			return joined, width + size
		}
	}
	return r, width
}
