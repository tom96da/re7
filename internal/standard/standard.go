// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

// Package standard is the default syntax of re7, which is that of Go's regexp.
package standard

import (
	"strings"
	"sync/atomic"
	"unicode"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/parse"
)

const (
	maxCount    = 1000
	hexBase     = 16
	octalBase   = 8
	decimalBase = 10
	// The digits of an octal escape, counting the first one.
	octalDigits = 3
)

//nolint:gochecknoglobals // avoids allocating a Spec for each call
var lazySpec atomic.Pointer[parse.Spec]

func Pattern(expr string) parse.Pattern { return parse.NewPattern(expr, spec(), 0, 0) }

// Is reports whether p is in the default syntax.
func Is(p parse.Pattern) bool {
	known, _ := parse.SpecOf(p)
	return known == spec()
}

func spec() *parse.Spec {
	if known := lazySpec.Load(); known != nil {
		return known
	}
	lazySpec.CompareAndSwap(nil, newSpec())
	return lazySpec.Load()
}

func newSpec() *parse.Spec {
	return parse.NewSpec(parse.Spec{Syntax: parse.Syntax{
		GroupOpen: '(', GroupClose: ')', Alternate: '|',
		Star: '*', Plus: '+', Quest: '?', Lazy: '?',
		RepeatOpen: '{', RepeatClose: '}',
		GroupExtension:   '?',
		RepeatAssertions: true,
		PlainCounts:      true,
		MaxCount:         maxCount,
		ValidUTF8:        true,
		FreeModifiers:    true,
		LeadingBracket:   true,
		CharacterRanges:  true,
		NamedClass:       namedClass,
		Escape:           escape,
		Extension:        extension,
		GroupName:        groupName,
		Modifier:         modifier,
		LineTerminators:  []ast.Range{{Lo: '\n', Hi: '\n'}},
	}, Template: template, Split: split})
}

func modifier(c byte) (parse.Options, bool) {
	switch c {
	case 'i':
		return parse.FoldCase, true
	case 'm':
		return parse.Multiline, true
	case 's':
		return parse.DotAll, true
	case 'U':
		return parse.Ungreedy, true
	}
	return 0, false
}

func extension(rest string) (parse.Extension, int) {
	for _, known := range []struct {
		prefix string
		is     parse.Extension
	}{
		{":", parse.Extension{NonCapturing: true}},
		{"P<", parse.Extension{Named: true}},
		{"<", parse.Extension{Named: true}},
	} {
		if len(rest) >= len(known.prefix) && rest[:len(known.prefix)] == known.prefix {
			return known.is, len(known.prefix)
		}
	}
	return parse.Extension{}, 0
}

// groupName reads a name and the > that ends it.
func groupName(c *parse.Cursor) (string, error) {
	start := c.Pos()
	for next, ok := c.Peek(); ok && (next == '_' || isAlphanumeric(next)); next, ok = c.Peek() {
		c.Rune()
	}
	if name := c.Since(start); name != "" && c.Eat(">") {
		return name, nil
	}
	return "", c.Fail("invalid named capture") //nolint:wrapcheck // already a *re7.SyntaxError
}

func isAlphanumeric(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

func escape(c byte, inClass bool) (parse.Escape, bool) {
	if class, ok := perlClass(c); ok {
		return class, true
	}
	if r, ok := controlCharacter(c); ok {
		return parse.Escape{Kind: parse.EscapeRune, Rune: r}, true
	}
	switch {
	case c == '0':
		return reader(octalEscape), true
	case '1' <= c && c < '0'+octalBase:
		return reader(longOctalEscape), true
	case c == 'x':
		return reader(hexEscape), true
	case c == 'p' || c == 'P':
		return propertyEscape(c == 'P'), true
	case c <= unicode.MaxASCII && !isAlphanumeric(c):
		return parse.Escape{Kind: parse.EscapeRune, Rune: rune(c)}, true
	case !inClass:
		return outside(c), true
	}
	return invalid(), true
}

// outside is an escape that has no meaning in a class.
func outside(c byte) parse.Escape {
	switch c {
	case 'A':
		return parse.Escape{Kind: parse.EscapeAssert, Assert: ast.AssertBeginText}
	case 'z':
		return parse.Escape{Kind: parse.EscapeAssert, Assert: ast.AssertEndText}
	case 'b':
		return parse.Escape{Kind: parse.EscapeAssert, Assert: ast.AssertWordBoundary}
	case 'B':
		return parse.Escape{Kind: parse.EscapeAssert, Assert: ast.AssertNotWordBoundary}
	case 'Q':
		return parse.Escape{Kind: parse.EscapeQuote, Name: `\E`}
	}
	return invalid()
}

func invalid() parse.Escape {
	return parse.Escape{Kind: parse.EscapeInvalid, Name: "invalid escape sequence"}
}

func reader(read func(*parse.Cursor) (rune, error)) parse.Escape {
	return parse.Escape{Kind: parse.EscapeRead, Read: read}
}

func controlCharacter(c byte) (rune, bool) {
	switch c {
	case 'a':
		return '\a', true
	case 'f':
		return '\f', true
	case 't':
		return '\t', true
	case 'n':
		return '\n', true
	case 'r':
		return '\r', true
	case 'v':
		return '\v', true
	}
	return 0, false
}

// octalEscape reads an octal escape from after its first digit.
func octalEscape(c *parse.Cursor) (rune, error) {
	c.Reset(c.Pos() - 1)
	var value rune
	for range octalDigits {
		next, ok := c.Peek()
		if !ok || next < '0' || next >= '0'+octalBase {
			break
		}
		value = value*octalBase + c.Rune() - '0'
	}
	return value, nil
}

// longOctalEscape needs a second digit, as a single one would look like a back reference.
func longOctalEscape(c *parse.Cursor) (rune, error) {
	if next, ok := c.Peek(); !ok || next < '0' || next >= '0'+octalBase {
		c.Reset(c.Pos() - 1)
		return 0, c.Fail("invalid escape sequence") //nolint:wrapcheck // already a *re7.SyntaxError
	}
	return octalEscape(c)
}

func hexEscape(c *parse.Cursor) (rune, error) {
	if !c.Eat("{") {
		if value, ok := c.Hex(2); ok { //nolint:mnd // the digits of one byte
			return value, nil
		}
		return 0, c.Fail("invalid escape sequence") //nolint:wrapcheck // already a *re7.SyntaxError
	}
	var value rune
	digits := 0
	for digit, ok := c.Hex(1); ok && value <= unicode.MaxRune; digit, ok = c.Hex(1) {
		value = value*hexBase + digit
		digits++
	}
	if digits == 0 || value > unicode.MaxRune || !c.Eat("}") {
		return 0, c.Fail("invalid escape sequence") //nolint:wrapcheck // already a *re7.SyntaxError
	}
	return value, nil
}

const metacharacters = `\.+*?()|[]{}^$`

// Quote returns s with a backslash before each metacharacter.
func Quote(s string) string {
	count := 0
	for i := range len(s) {
		if strings.IndexByte(metacharacters, s[i]) >= 0 {
			count++
		}
	}
	// Avoids a copy of a string that has nothing to quote.
	if count == 0 {
		return s
	}
	quoted := make([]byte, 0, len(s)+count)
	for i := range len(s) {
		if strings.IndexByte(metacharacters, s[i]) >= 0 {
			quoted = append(quoted, '\\')
		}
		quoted = append(quoted, s[i])
	}
	return string(quoted)
}
