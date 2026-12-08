// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tom96da/re7/internal/parse"
)

const zeroWidthNonJoiner, zeroWidthJoiner = '‌', '‍'

// groupName reads a group name and the > that ends it.
func groupName(c *parse.Cursor) (string, error) {
	var name strings.Builder
	for !c.Eat(">") {
		r, err := nameCharacter(c)
		if err != nil {
			return "", err
		}
		if !inName(r, name.Len() == 0) {
			return "", c.Fail("invalid group name") //nolint:wrapcheck // already a *re7.SyntaxError
		}
		name.WriteRune(r)
	}
	if name.Len() == 0 {
		return "", c.Fail("invalid group name") //nolint:wrapcheck // already a *re7.SyntaxError
	}
	return name.String(), nil
}

// nameCharacter reads a whole code point, written as it is or as an escape, with or without the u flag.
func nameCharacter(c *parse.Cursor) (rune, error) {
	if c.Eat(`\u`) {
		return codePointEscape(c)
	}
	if _, ok := c.Peek(); !ok {
		return 0, c.Fail("invalid group name") //nolint:wrapcheck // already a *re7.SyntaxError
	}
	return c.CodePoint(), nil
}

func inName(r rune, first bool) bool {
	switch {
	case r == '$' || r == '_':
		return true
	case r < utf8.RuneSelf:
		b := byte(r) //nolint:gosec // it is ASCII here
		return isLetter(b) || !first && isDigit(b)
	case !first && (r == zeroWidthNonJoiner || r == zeroWidthJoiner):
		return true
	}
	property := "ID_Continue"
	if first {
		property = "ID_Start"
	}
	_, found := slices.BinarySearchFunc(rangesOf(propertyKey{kind: kindBinary, name: property}), r, compareRange)
	return found
}

// strictNamedReference reads the <name> of \k<name>.
func strictNamedReference(c *parse.Cursor) (parse.Reference, error) {
	if !c.Eat("<") {
		c.Reset(c.Pos() - 1)
		return parse.Reference{}, c.Fail("invalid named reference") //nolint:wrapcheck // already a *re7.SyntaxError
	}
	name, err := groupName(c)
	return parse.Reference{Name: name}, err
}
