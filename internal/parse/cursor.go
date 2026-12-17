// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package parse

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/tom96da/re7/internal/unit"
)

const hexBase, hexLetters = 16, 10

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

type Cursor struct {
	src string
	pos int

	codeUnits bool

	count   int
	counted bool
}

// Count returns what of reports for the whole pattern, calling it only the first time.
func (c *Cursor) Count(of func(pattern string) int) int {
	// Avoids reading the whole pattern again for each escape.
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
	if r, width := c.surrogate(c.pos); width > 0 {
		c.pos += width
		// A lead and a trail written one after the other are one character, as their escapes are.
		if low, size := c.surrogate(c.pos); size > 0 {
			if joined := utf16.DecodeRune(r, low); joined != utf8.RuneError {
				c.pos += size
				return joined
			}
		}
		return r
	}
	r, width := utf8.DecodeRuneInString(c.src[c.pos:])
	c.pos += width
	return r
}

func (c *Cursor) Since(start int) string { return c.src[start:c.pos] }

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

func (c *Cursor) codeUnit() rune {
	if r, width := c.surrogate(c.pos); width > 0 {
		c.pos += width
		return r
	}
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

// surrogate reads the surrogate that WTF-8 writes at pos, which UTF-8 does not allow, and returns its width,
// or 0 if there is none.
func (c *Cursor) surrogate(pos int) (rune, int) {
	if pos+surrogateWidth > len(c.src) || c.src[pos] != surrogateFirst {
		return 0, 0
	}
	second, third := c.src[pos+1], c.src[pos+2]
	if second < secondMin || second > secondMax || third < thirdMin || third > secondMax {
		return 0, 0
	}
	return surrogateBase | rune(second&sixBits)<<sixBitsShift | rune(third&sixBits), surrogateWidth
}
