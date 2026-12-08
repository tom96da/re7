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
	// The number as written could overflow while it is read.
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
	if number <= c.Count(summarize)>>1 {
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
	// Three digits after 4 to 7 would go past one byte.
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

// summarize returns twice the number of capturing groups, plus one if any of them is named.
func summarize(expr string) int {
	groups, named := 0, 0
	eachGroup(expr, func(name int) {
		groups++
		if name > 0 {
			named = 1
		}
	})
	return groups<<1 | named
}

// eachGroup calls yield for each capturing group with the offset of its name, or 0 if it has none.
func eachGroup(expr string, yield func(name int)) {
	inClass := false
	for i := 0; i < len(expr); i++ {
		switch expr[i] {
		case '\\':
			i++
		case '[':
			inClass = true
		case ']':
			inClass = false
		case '(':
			if !inClass {
				yieldIfCaptures(expr, i+1, yield)
			}
		}
	}
}

// yieldIfCaptures takes the offset just after the ( of a group.
func yieldIfCaptures(expr string, at int, yield func(name int)) {
	rest := expr[at:]
	switch {
	case !strings.HasPrefix(rest, "?"):
		yield(0)
	case strings.HasPrefix(rest, "?<") && !strings.HasPrefix(rest, "?<=") && !strings.HasPrefix(rest, "?<!"):
		yield(at + len("?<"))
	}
}

// namedReference reads what follows \k, which is the letter itself in a pattern that names no group.
func namedReference(c *parse.Cursor) (rune, error) {
	if c.Count(summarize)&1 == 0 {
		return 'k', nil
	}
	return strictNamedReference(c)
}

// classLetterK reads \k in a class, which a pattern that names a group does not allow.
func classLetterK(c *parse.Cursor) (rune, error) {
	if c.Count(summarize)&1 == 0 {
		return 'k', nil
	}
	c.Reset(c.Pos() - 1)
	return 0, c.Fail("invalid escape") //nolint:wrapcheck // already a *re7.SyntaxError
}
