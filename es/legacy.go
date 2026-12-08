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
func decimalEscape(c *parse.Cursor) (parse.Reference, error) {
	first := c.Pos()
	if n := number(c); n <= c.Count(summarize)>>1 {
		return parse.Reference{Number: n}, nil
	}
	c.Reset(first)
	r, err := octalEscape(c)
	return parse.Reference{Rune: r}, err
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
			if inClass {
				continue
			}
			captures, hasName := opening(expr[i+1:])
			if captures {
				groups++
			}
			if hasName {
				named = 1
			}
		}
	}
	return groups<<1 | named
}

// opening takes what follows the ( of a group, and reports whether it captures and whether it has a name.
func opening(rest string) (bool, bool) {
	if !strings.HasPrefix(rest, "?") {
		return true, false
	}
	named := strings.HasPrefix(rest, "?<") && !strings.HasPrefix(rest, "?<=") && !strings.HasPrefix(rest, "?<!")
	return named, named
}

// namedReference reads what follows \k, which is the letter itself in a pattern that names no group.
func namedReference(c *parse.Cursor) (parse.Reference, error) {
	if c.Count(summarize)&1 == 0 {
		return parse.Reference{Rune: 'k'}, nil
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
