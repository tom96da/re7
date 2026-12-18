// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import "github.com/tom96da/re7/internal/parse"

// templateMarks are the bytes that give a replacement a meaning beyond itself.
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
		if !special(c, dollar) {
			c.Text(dollar, dollar+1)
			c.Reset(dollar + 1)
		}
	}
}

func special(c *parse.TemplateCursor, dollar int) bool {
	next, ok := c.Peek()
	switch {
	case !ok:
		return false
	case next == '$':
		c.Rune()
		c.Text(dollar, dollar+1)
	case next == '&':
		c.Rune()
		c.Group(0)
	case next == '`':
		c.Rune()
		c.Before()
	case next == '\'':
		c.Rune()
		c.After()
	case '0' <= next && next <= '9':
		return numbered(c)
	case next == '<' && c.Named:
		return named(c)
	default:
		return false
	}
	return true
}

func numbered(c *parse.TemplateCursor) bool {
	first := int(c.Rune() - '0')
	if second, ok := c.Peek(); ok && '0' <= second && second <= '9' {
		if both := first*decimalBase + int(second-'0'); 1 <= both && both <= c.Groups {
			c.Rune()
			c.Group(both)
			return true
		}
	}
	if first < 1 || first > c.Groups {
		return false
	}
	c.Group(first)
	return true
}

func named(c *parse.TemplateCursor) bool {
	c.Rune()
	from := c.Pos()
	for r, ok := c.Peek(); ok && r != '>'; r, ok = c.Peek() {
		c.Rune()
	}
	if c.Done() {
		return false
	}
	c.Name(c.Slice(from, c.Pos()))
	c.Rune()
	return true
}
