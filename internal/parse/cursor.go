// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package parse

import (
	"strings"
	"unicode/utf8"

	"github.com/tom96da/re7/internal/unit"
)

const hexBase, hexLetters = 16, 10

type Cursor struct {
	src string
	pos int

	codeUnits bool

	count   int
	counted bool
}

// Count returns what of reports for the whole pattern, calling it only the first time.
func (c *Cursor) Count(of func(pattern string) int) int {
	// Calling each time takes quadratic time for a pattern full of escapes.
	if !c.counted {
		c.count, c.counted = of(c.src), true
	}
	return c.count
}

// Eat steps over token if it is next.
func (c *Cursor) Eat(token string) bool {
	if !strings.HasPrefix(c.src[c.pos:], token) {
		return false
	}
	c.pos += len(token)
	return true
}

// Peek returns the next byte, or false at the end.
func (c *Cursor) Peek() (byte, bool) {
	if c.pos >= len(c.src) {
		return 0, false
	}
	return c.src[c.pos], true
}

// Rune reads the next character.
func (c *Cursor) Rune() rune {
	if c.codeUnits && c.src[c.pos] >= utf8.RuneSelf {
		return c.codeUnit()
	}
	return c.CodePoint()
}

// CodePoint reads the next code point, even where a character is a code unit.
func (c *Cursor) CodePoint() rune {
	r, width := utf8.DecodeRuneInString(c.src[c.pos:])
	c.pos += width
	return r
}

// Source is the whole pattern.
func (c *Cursor) Source() string { return c.src }

// Pos is the byte offset to be given back to Reset.
func (c *Cursor) Pos() int { return c.pos }

func (c *Cursor) Reset(pos int) { c.pos = pos }

// Hex reads exactly n hex digits, or nothing.
func (c *Cursor) Hex(n int) (rune, bool) {
	if c.pos+n > len(c.src) {
		return 0, false
	}
	var value rune
	for _, b := range []byte(c.src[c.pos : c.pos+n]) {
		digit := hexValue(b)
		if digit < 0 {
			return 0, false
		}
		value = value*hexBase + digit
	}
	c.pos += n
	return value, true
}

// Fail returns a *SyntaxError at the current position.
func (c *Cursor) Fail(msg string) error {
	return &SyntaxError{Pattern: c.src, Offset: c.pos, Msg: msg}
}

// Unsupported returns a *SyntaxError for something the dialect has and re7 does not implement yet.
func (c *Cursor) Unsupported(what string) error {
	return &SyntaxError{Pattern: c.src, Offset: c.pos, Msg: what + " is not supported yet", Err: ErrUnsupported}
}

func (c *Cursor) codeUnit() rune {
	r, width := unit.Decode([]byte(c.src), c.pos)
	c.pos += width
	return r
}

func hexValue(b byte) rune {
	switch {
	case '0' <= b && b <= '9':
		return rune(b - '0')
	case 'a' <= b && b <= 'f':
		return rune(b-'a') + hexLetters
	case 'A' <= b && b <= 'F':
		return rune(b-'A') + hexLetters
	}
	return -1
}
