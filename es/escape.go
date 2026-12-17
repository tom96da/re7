// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/tom96da/re7/internal/unit"
)

const (
	maxByte    = 0xff
	maxUnit    = 0xffff
	byteDigits = 2
	unitDigits = 4
)

// Escape is RegExp.escape, which writes s so that it matches itself. The input s may hold a surrogate written as WTF-8.
func Escape(s string) string {
	points := make([]rune, 0, len(s))
	for i := 0; i < len(s); {
		c, width := unit.CodePoint(s, i)
		points = append(points, c)
		i += width
	}
	return string(escapePoints(points))
}

// EscapeUTF16 escapes a string in UTF-16, where a lone surrogate is a character.
func EscapeUTF16(u []uint16) []uint16 {
	var points []rune
	for i := 0; i < len(u); i++ {
		c := rune(u[i])
		if utf16.IsSurrogate(c) && i+1 < len(u) {
			if joined := utf16.DecodeRune(c, rune(u[i+1])); joined != utf8.RuneError {
				c = joined
				i++
			}
		}
		points = append(points, c)
	}
	var out []uint16
	for _, c := range escapePoints(points) {
		out = utf16.AppendRune(out, c)
	}
	return out
}

func EscapeLatin1(b []byte) []byte {
	points := make([]rune, len(b))
	for i, c := range b {
		points[i] = rune(c)
	}
	out := escapePoints(points)
	bytes := make([]byte, len(out))
	for i, c := range out {
		bytes[i] = byte(c) //nolint:gosec // the characters of a Latin-1 string and the escapes are below 256
	}
	return bytes
}

// escapePoints is EncodeForRegExpEscape applied to each code point.
func escapePoints(points []rune) []rune {
	out := make([]rune, 0, len(points))
	for i, c := range points {
		switch {
		case i == 0 && (c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'):
			// A digit or a letter first could continue an escape or a group before it.
			out = append(out, hexEscape(c)...)
		default:
			out = append(out, encode(c)...)
		}
	}
	return out
}

func encode(c rune) []rune {
	if c == '/' || isSyntax(c) {
		return []rune{'\\', c}
	}
	switch c {
	case '\t':
		return []rune(`\t`)
	case '\n':
		return []rune(`\n`)
	case '\v':
		return []rune(`\v`)
	case '\f':
		return []rune(`\f`)
	case '\r':
		return []rune(`\r`)
	}
	if isPunctuator(c) || isSpace(c) || c >= 0xd800 && c <= 0xdfff {
		return hexEscape(c)
	}
	return []rune{c}
}

func isSyntax(c rune) bool {
	switch c {
	case '^', '$', '\\', '.', '*', '+', '?', '(', ')', '[', ']', '{', '}', '|':
		return true
	}
	return false
}

func isPunctuator(c rune) bool {
	switch c {
	case ',', '-', '=', '<', '>', '#', '&', '!', '%', ':', ';', '@', '~', '\'', '`', '"':
		return true
	}
	return false
}

// isSpace is WhiteSpace or LineTerminator of ECMAScript.
func isSpace(c rune) bool {
	switch c {
	case '\t', '\v', '\f', '\ufeff', '\n', '\r', '\u2028', '\u2029':
		return true
	}
	return unicode.Is(unicode.Zs, c)
}

// hexEscape writes c as \xHH, or as \uHHHH for each unit if it is above a byte.
func hexEscape(c rune) []rune {
	switch {
	case c <= maxByte:
		return []rune(`\x` + pad(strconv.FormatInt(int64(c), hexBase), byteDigits))
	case c > maxUnit:
		high, low := utf16.EncodeRune(c)
		return append(hexEscape(high), hexEscape(low)...)
	}
	return []rune(`\u` + pad(strconv.FormatInt(int64(c), hexBase), unitDigits))
}

func pad(digits string, width int) string {
	for len(digits) < width {
		digits = "0" + digits
	}
	return digits
}

// escapeSource is EscapeRegExpPattern: what can stand between slashes, for the same expression.
func escapeSource(source string) string {
	if source == "" {
		return "(?:)"
	}
	var out strings.Builder
	inClass := false
	for i := 0; i < len(source); {
		c, width := utf8.DecodeRuneInString(source[i:])
		raw := source[i : i+width]
		i += width
		if c == '\\' && i < len(source) {
			// A line terminator after a backslash is written as its escape alone.
			next, nextWidth := utf8.DecodeRuneInString(source[i:])
			if escape, found := lineTerminatorEscape(next); found {
				raw = escape
			} else {
				raw += source[i : i+nextWidth]
			}
			i += nextWidth
			out.WriteString(raw)
			continue
		}
		if c == '/' && !inClass {
			raw = "\\/"
		} else if escape, found := lineTerminatorEscape(c); found {
			raw = escape
		}
		switch c {
		case '[':
			inClass = true
		case ']':
			inClass = false
		}
		out.WriteString(raw)
	}
	return out.String()
}

// lineTerminatorEscape returns how a line terminator is written in an expression.
func lineTerminatorEscape(c rune) (string, bool) {
	switch c {
	case '\n':
		return "\\n", true
	case '\r':
		return "\\r", true
	case '\u2028':
		return "\\u2028", true
	case '\u2029':
		return "\\u2029", true
	}
	return "", false
}
