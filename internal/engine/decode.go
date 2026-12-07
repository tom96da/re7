// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

// Latin1 is a byte of Latin-1 text.
// Not unsigned, because sharing byte's shape would leave the UTF-8 decoding in the code made for Latin-1.
type Latin1 int8

// Unit is a code unit of the text to match, and its type tells the encoding.
type Unit interface {
	byte | Latin1 | uint16 // UTF-8, Latin-1 and UTF-16.
}

func isUTF8[T Unit]() bool {
	var zero T
	return unsafe.Sizeof(zero) == 1 && ^zero > 0
}

func isUTF16[T Unit]() bool {
	var zero T
	return unsafe.Sizeof(zero) == unsafe.Sizeof(uint16(0))
}

func value[T Unit](u T) rune {
	if isUTF16[T]() {
		return rune(uint16(u))
	}
	return rune(uint8(u))
}

// utf8Bytes is only for UTF-8, whose units are bytes.
func utf8Bytes[T Unit](s []T) []byte {
	// Not unsafe.Slice, whose run-time checks showed in the matching time.
	return *(*[]byte)(unsafe.Pointer(&s)) //nolint:gosec // the same layout
}

// next decodes the code point at pos. The width is 0 at the end of s.
func next[T Unit](s []T, pos int) (rune, int) {
	if pos >= len(s) {
		return 0, 0
	}
	r := value(s[pos])
	// Not left to DecodeRune, because a call for every ASCII unit showed in the matching time.
	if r < utf8.RuneSelf {
		return r, 1
	}
	if isUTF8[T]() {
		return utf8.DecodeRune(utf8Bytes(s[pos:]))
	}
	if isUTF16[T]() && utf16.IsSurrogate(r) {
		return pair(s, pos, r)
	}
	return r, 1
}

const pairWidth = 2

// pair reads the surrogate at pos with the one after it; a lone surrogate stands for itself.
func pair[T Unit](s []T, pos int, first rune) (rune, int) {
	if pos+1 < len(s) {
		if r := utf16.DecodeRune(first, value(s[pos+1])); r != utf8.RuneError {
			return r, pairWidth
		}
	}
	return first, 1
}

// last decodes the code point that ends at pos, which is not 0.
func last[T Unit](s []T, pos int) rune {
	r := value(s[pos-1])
	if isUTF8[T]() && r >= utf8.RuneSelf {
		r, _ = utf8.DecodeLastRune(utf8Bytes(s[:pos]))
	}
	if isUTF16[T]() && pos > 1 {
		if joined := utf16.DecodeRune(value(s[pos-2]), r); joined != utf8.RuneError {
			return joined
		}
	}
	return r
}
