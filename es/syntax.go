// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"strings"
	"sync/atomic"
	"unicode"
	"unicode/utf16"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/parse"
)

const (
	controlMod = 32
	hexBase    = 16
	hexByteLen = 2
	hexUnitLen = 4
)

// grammar is which grammar of a pattern is read, as the u flag and the v flag select another.
type grammar uint8

const (
	grammarLegacy grammar = iota
	grammarUnicode
	grammarSets
	grammars
)

func grammarOf(flags Flag) grammar {
	switch {
	case flags.has(UnicodeSets):
		return grammarSets
	case flags.has(Unicode):
		return grammarUnicode
	}
	return grammarLegacy
}

//nolint:gochecknoglobals // avoids allocating a Spec for each call
var lazySpecs [grammars]atomic.Pointer[parse.Spec]

func spec(kind grammar) *parse.Spec {
	cache := &lazySpecs[kind]
	if known := cache.Load(); known != nil {
		return known
	}
	// From knows the patterns of this package by their Spec, so the first one stored stays.
	cache.CompareAndSwap(nil, newSpec(kind))
	return cache.Load()
}

func newSpec(kind grammar) *parse.Spec {
	terminators := lineTerminatorRanges()
	definition := parse.Spec{
		Syntax: parse.Syntax{
			GroupOpen: '(', GroupClose: ')', Alternate: '|',
			Star: '*', Plus: '+', Quest: '?', Lazy: '?',
			RepeatOpen: '{', RepeatClose: '}',
			GroupExtension:  '?',
			Escape:          readEscape,
			Extension:       extension,
			GroupName:       groupName,
			UniqueNames:     true,
			Modifier:        modifier,
			LineTerminators: terminators,
		},
		Rules: ast.Rules{
			ResetCaptures: true, RejectEmptyIterations: true, EmptyAfterMatch: true, LineTerminators: terminators,
		},
		Template: template,
		Split:    splitText,
		Check:    checkSettings,
	}
	if kind == grammarLegacy {
		definition.Rules.CodeUnits = true
		definition.Rules.Canonicalize, definition.Rules.Irregular = canonicalize, irregular
		return parse.NewSpec(definition)
	}
	definition.Syntax.Escape = strictEscape
	definition.Syntax.Strict = true
	definition.Rules.FoldedWordBoundary = true
	if kind == grammarSets {
		definition.Syntax.Escape = setsEscape
		definition.Syntax.ClassReader = readClassSet
	}
	return parse.NewSpec(definition)
}

func options(flags Flag) parse.Options {
	var out parse.Options
	if flags.has(IgnoreCase) {
		out |= parse.FoldCase
	}
	if flags.has(Multiline) {
		out |= parse.Multiline
	}
	if flags.has(DotAll) {
		out |= parse.DotAll
	}
	return out
}

func modifier(c byte) (parse.Options, bool) {
	flag, ok := flagOf(rune(c))
	option := options(flag)
	return option, ok && option != 0
}

func extension(rest string) (parse.Extension, int) {
	switch {
	case strings.HasPrefix(rest, ":"):
		return parse.Extension{NonCapturing: true}, 1
	case strings.HasPrefix(rest, "<") && !strings.HasPrefix(rest, "<=") && !strings.HasPrefix(rest, "<!"):
		return parse.Extension{Named: true}, 1
	case strings.HasPrefix(rest, "="):
		return parse.Extension{Look: true}, 1
	case strings.HasPrefix(rest, "!"):
		return parse.Extension{Look: true, Negate: true}, 1
	case strings.HasPrefix(rest, "<="):
		return parse.Extension{Look: true, Behind: true}, len("<=")
	case strings.HasPrefix(rest, "<!"):
		return parse.Extension{Look: true, Behind: true, Negate: true}, len("<!")
	}
	return parse.Extension{}, 0
}

func readEscape(c byte, inClass bool) (parse.Escape, bool) {
	if ranges, negate, ok := escapeSet(c); ok {
		return parse.Escape{Kind: parse.EscapeSet, Set: ranges, Negate: negate}, true
	}
	if r, ok := controlCharacter(c); ok {
		return parse.Escape{Kind: parse.EscapeRune, Rune: r}, true
	}
	switch c {
	case '0':
		return reader(octalEscape), true
	case 'x':
		return reader(byteEscape), true
	case 'u':
		return reader(unitEscape), true
	}
	if inClass {
		return classEscape(c)
	}
	return atomEscape(c)
}

func classEscape(c byte) (parse.Escape, bool) {
	switch {
	case c == 'b':
		return parse.Escape{Kind: parse.EscapeRune, Rune: '\b'}, true
	case c == 'c':
		return reader(classControlEscape), true
	case c == 'k':
		return reader(classLetterK), true
	case '1' <= c && c <= '7':
		return reader(octalEscape), true
	}
	return parse.Escape{}, false
}

func atomEscape(c byte) (parse.Escape, bool) {
	switch {
	case c == 'c':
		return reader(controlEscape), true
	case '1' <= c && c <= '9':
		return referrer(decimalEscape), true
	case c == 'k':
		return referrer(namedReference), true
	}
	return positional(c)
}

func positional(c byte) (parse.Escape, bool) {
	switch {
	case c == 'b':
		return parse.Escape{Kind: parse.EscapeAssert, Assert: ast.AssertWordBoundary}, true
	case c == 'B':
		return parse.Escape{Kind: parse.EscapeAssert, Assert: ast.AssertNotWordBoundary}, true
	case '1' <= c && c <= '9':
		return referrer(numberedReference), true
	case c == 'k':
		return referrer(strictNamedReference), true
	}
	return parse.Escape{}, false
}

func reader(read func(*parse.Cursor) (rune, error)) parse.Escape {
	return parse.Escape{Kind: parse.EscapeRead, Read: read}
}

func referrer(read func(*parse.Cursor) (parse.Reference, error)) parse.Escape {
	return parse.Escape{Kind: parse.EscapeReference, ReadReference: read}
}

func numberedReference(c *parse.Cursor) (parse.Reference, error) {
	return parse.Reference{Number: number(c)}, nil
}

// number reads the digits of a reference from after the first one.
func number(c *parse.Cursor) int {
	c.Reset(c.Pos() - 1)
	value := 0
	for next, ok := c.Peek(); ok && isDigit(next); next, ok = c.Peek() {
		value = min(value*decimalBase+int(c.Rune()-'0'), maxReference)
	}
	return value
}

func controlCharacter(c byte) (rune, bool) {
	switch c {
	case 't':
		return '\t', true
	case 'n':
		return '\n', true
	case 'v':
		return '\v', true
	case 'f':
		return '\f', true
	case 'r':
		return '\r', true
	}
	return 0, false
}

// controlEscape reads the letter of \cX, or rewinds so that the c is read again.
func controlEscape(c *parse.Cursor) (rune, error) {
	if next, ok := c.Peek(); ok && isLetter(next) {
		return c.Rune() % controlMod, nil
	}
	c.Reset(c.Pos() - 1)
	return '\\', nil
}

func isLetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }

func byteEscape(c *parse.Cursor) (rune, error) {
	if value, ok := c.Hex(hexByteLen); ok {
		return value, nil
	}
	return 'x', nil
}

func unitEscape(c *parse.Cursor) (rune, error) {
	if value, ok := c.Hex(hexUnitLen); ok {
		return value, nil
	}
	return 'u', nil
}

// surrogateEscape reads the digits of \uXXXX, with the \u that follows if the two are one character.
func surrogateEscape(c *parse.Cursor) (rune, error) {
	high, ok := c.Hex(hexUnitLen)
	if !ok {
		return 0, c.Fail("invalid unicode escape") //nolint:wrapcheck // already a *re7.SyntaxError
	}
	if !utf16.IsSurrogate(high) || high >= 0xdc00 {
		return high, nil
	}
	saved := c.Pos()
	if c.Eat(`\u`) {
		if low, found := c.Hex(hexUnitLen); found && low >= 0xdc00 && utf16.IsSurrogate(low) {
			return utf16.DecodeRune(high, low), nil
		}
	}
	c.Reset(saved)
	return high, nil
}

// strictEscape is the escape of the u flag, which knows every byte so that none stands for itself
// by default.
func strictEscape(c byte, inClass bool) (parse.Escape, bool) {
	if ranges, negate, ok := escapeSet(c); ok {
		set := parse.Escape{Kind: parse.EscapeSet, Set: ranges, Negate: negate}
		if c == 'w' || c == 'W' {
			set.FoldSet = foldedWordRanges()
		}
		return set, true
	}
	if r, ok := controlCharacter(c); ok {
		return parse.Escape{Kind: parse.EscapeRune, Rune: r}, true
	}
	switch c {
	case '0':
		return reader(strictNulEscape), true
	case 'c':
		return reader(strictControlEscape), true
	case 'x':
		return reader(strictByteEscape), true
	case 'u':
		return reader(codePointEscape), true
	case '^', '$', '\\', '.', '*', '+', '?', '(', ')', '[', ']', '{', '}', '|', '/':
		return parse.Escape{Kind: parse.EscapeRune, Rune: rune(c)}, true
	case 'p', 'P':
		read := property
		if c == 'P' {
			read = notProperty
		}
		return parse.Escape{Kind: parse.EscapeReadSet, ReadSet: read}, true
	}
	return strictPositional(c, inClass)
}

func strictPositional(c byte, inClass bool) (parse.Escape, bool) {
	switch {
	case inClass && c == 'b':
		return parse.Escape{Kind: parse.EscapeRune, Rune: '\b'}, true
	case inClass && c == '-':
		return parse.Escape{Kind: parse.EscapeRune, Rune: '-'}, true
	case !inClass:
		if known, ok := positional(c); ok {
			return known, true
		}
	}
	return parse.Escape{Kind: parse.EscapeInvalid, Name: "invalid escape"}, true
}

func strictNulEscape(c *parse.Cursor) (rune, error) {
	if next, ok := c.Peek(); ok && '0' <= next && next <= '9' {
		return 0, c.Fail("invalid decimal escape") //nolint:wrapcheck // already a *re7.SyntaxError
	}
	return 0, nil
}

func strictControlEscape(c *parse.Cursor) (rune, error) {
	if next, ok := c.Peek(); ok && isLetter(next) {
		return c.Rune() % controlMod, nil
	}
	return 0, c.Fail("invalid control escape") //nolint:wrapcheck // already a *re7.SyntaxError
}

func strictByteEscape(c *parse.Cursor) (rune, error) {
	if value, ok := c.Hex(hexByteLen); ok {
		return value, nil
	}
	return 0, c.Fail("invalid hex escape") //nolint:wrapcheck // already a *re7.SyntaxError
}

func codePointEscape(c *parse.Cursor) (rune, error) {
	if c.Eat("{") {
		return bracedCodePoint(c)
	}
	return surrogateEscape(c)
}

func bracedCodePoint(c *parse.Cursor) (rune, error) {
	var value rune
	digits := 0
	for ; ; digits++ {
		digit, ok := c.Hex(1)
		if !ok {
			break
		}
		// A long run of digits would overflow a value accumulated past the limit.
		value = min(value*hexBase+digit, unicode.MaxRune+1)
	}
	if digits == 0 || value > unicode.MaxRune || !c.Eat("}") {
		return 0, c.Fail("invalid unicode escape") //nolint:wrapcheck // already a *re7.SyntaxError
	}
	return value, nil
}
