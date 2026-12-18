// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package standard

import (
	"unicode"

	"github.com/tom96da/re7/internal/parse"
)

// maxReference is the number from which a name of digits is not a group number.
const maxReference = 1e8

// templateMarks are the bytes that give a template a meaning beyond itself.
const templateMarks = "$"

func template(c *parse.TemplateCursor) {
	for !c.Done() {
		start := c.Pos()
		for r, ok := c.Peek(); ok && r != '$'; r, ok = c.Peek() {
			c.Rune()
		}
		c.Text(start, c.Pos())
		if c.Done() {
			return
		}
		dollar := c.Pos()
		c.Rune()
		if c.Eat("$") {
			c.Text(dollar, dollar+1)
			continue
		}
		if !reference(c) {
			c.Text(dollar, dollar+1)
			c.Reset(dollar + 1)
		}
	}
}

func reference(c *parse.TemplateCursor) bool {
	braced := c.Eat("{")
	from := c.Pos()
	for r, ok := c.Peek(); ok && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'); r, ok = c.Peek() {
		c.Rune()
	}
	to := c.Pos()
	if to == from || braced && !c.Eat("}") {
		return false
	}
	name := c.Slice(from, to)
	if number, ok := asNumber(name); ok {
		c.Group(number)
	} else {
		c.Name(name)
	}
	return true
}

func asNumber(name string) (int, bool) {
	if name[0] == '0' && len(name) > 1 {
		return 0, false
	}
	number := 0
	for i := range len(name) {
		if name[i] < '0' || '9' < name[i] || number >= maxReference {
			return 0, false
		}
		number = number*decimalBase + int(name[i]-'0')
	}
	return number, true
}
