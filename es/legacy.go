// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"strings"

	"github.com/tom96da/re7/internal/parse"
)

const (
	decimalBase = 10
	octalBase   = 8
	// Not the number as written, which could overflow while it is read.
	maxReference = 1 << 30
)

// decimalEscape reads \1 and the like, which refer to a group only if the pattern has that many.
func decimalEscape(c *parse.Cursor) (rune, error) {
	start := c.Pos() - 1
	c.Reset(start)
	number := 0
	for next, ok := c.Peek(); ok && isDigit(next); next, ok = c.Peek() {
		number = min(number*decimalBase+int(c.Rune()-'0'), maxReference)
	}
	if number <= c.Count(countGroups) {
		c.Reset(start)
		return 0, c.Unsupported("back reference") //nolint:wrapcheck // already a *re7.SyntaxError
	}
	c.Reset(start + 1)
	return octalEscape(c)
}

// octalEscape reads an octal escape from after its first digit. An 8 or a 9 stands for itself.
func octalEscape(c *parse.Cursor) (rune, error) {
	c.Reset(c.Pos() - 1)
	value := c.Rune()
	if value >= '0'+octalBase {
		return value, nil
	}
	// Not three digits after 4 to 7, which would go past one byte.
	more := 1
	if value <= '3' {
		more = 2
	}
	value -= '0'
	for next, ok := c.Peek(); more > 0 && ok && '0' <= next && next < '0'+octalBase; next, ok = c.Peek() {
		value = value*octalBase + c.Rune() - '0'
		more--
	}
	return value, nil
}

// classControlEscape also takes a digit or an underscore for the letter of \cX.
func classControlEscape(c *parse.Cursor) (rune, error) {
	if next, ok := c.Peek(); ok && (isDigit(next) || next == '_') {
		return c.Rune() % controlMod, nil
	}
	return controlEscape(c)
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

func countGroups(expr string) int {
	groups, inClass := 0, false
	for i := 0; i < len(expr); i++ {
		switch expr[i] {
		case '\\':
			i++
		case '[':
			inClass = true
		case ']':
			inClass = false
		case '(':
			if !inClass && captures(expr[i+1:]) {
				groups++
			}
		}
	}
	return groups
}

// captures reports whether the group that opens just before rest has a number.
func captures(rest string) bool {
	if !strings.HasPrefix(rest, "?") {
		return true
	}
	return strings.HasPrefix(rest, "?<") && !strings.HasPrefix(rest, "?<=") && !strings.HasPrefix(rest, "?<!")
}
