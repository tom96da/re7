// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"github.com/tom96da/re7/internal/unit"
)

// Latin1 is a byte of Latin-1 text.
// Signed to keep the UTF-8 decoding out of the code made for Latin-1, by not sharing the shape of byte.
type Latin1 int8

// Unit is a code unit of the text to match, and its type tells the encoding.
type Unit interface {
	byte | Latin1 | uint16 // UTF-8, Latin-1 and UTF-16.
}

// mode tells whether the text is read as code points or as the code units of UTF-16.
type mode interface {
	codePoints | codeUnits
}

// Types, not values, to keep a branch on the mode out of the code made for one.
type (
	codePoints struct{}
	codeUnits  bool
)

func inUnits[M mode]() bool {
	var zero M
	return unsafe.Sizeof(zero) != 0
}

func isLatin1[T Unit]() bool {
	var zero T
	return unsafe.Sizeof(zero) == 1 && ^zero < 0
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
	// Avoids the run-time checks of unsafe.Slice.
	return *(*[]byte)(unsafe.Pointer(&s)) //nolint:gosec // the same layout
}

// fourByteLead is the least byte that starts a character of 4 bytes.
const fourByteLead = 0xf0

// next decodes the character at pos. The width is 0 at the end of s.
func next[M mode, T Unit](s []T, pos int) (rune, int) {
	if pos >= len(s) {
		return 0, 0
	}
	r := value(s[pos])
	// Avoids a call for every ASCII unit.
	if r < utf8.RuneSelf {
		return r, 1
	}
	if isUTF8[T]() {
		// Avoids calling unit.Decode for most characters.
		if inUnits[M]() && (r >= fourByteLead || !utf8.RuneStart(byte(r))) {
			return unit.Decode(utf8Bytes(s), pos)
		}
		return utf8.DecodeRune(utf8Bytes(s[pos:]))
	}
	if isUTF16[T]() && !inUnits[M]() && utf16.IsSurrogate(r) {
		return pair(s, pos, r)
	}
	return r, 1
}

const pairWidth = 2

// pair reads the surrogate at pos with the one after it. A lone surrogate stands for itself.
func pair[T Unit](s []T, pos int, first rune) (rune, int) {
	if pos+1 < len(s) {
		if r := utf16.DecodeRune(first, value(s[pos+1])); r != utf8.RuneError {
			return r, pairWidth
		}
	}
	return first, 1
}

// prev decodes the character that ends at pos, which is not 0, and returns its width.
func prev[M mode, T Unit](s []T, pos int) (rune, int) {
	if isUTF8[T]() {
		if inUnits[M]() {
			return unit.DecodeLast(utf8Bytes(s), pos)
		}
		return utf8.DecodeLastRune(utf8Bytes(s[:pos]))
	}
	r := value(s[pos-1])
	if isUTF16[T]() && !inUnits[M]() && pos > 1 {
		if joined := utf16.DecodeRune(value(s[pos-2]), r); joined != utf8.RuneError {
			return joined, pairWidth
		}
	}
	return r, 1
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
