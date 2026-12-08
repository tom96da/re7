// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"strings"
	"sync/atomic"
	"unicode/utf16"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/parse"
)

const (
	controlMod = 32
	hexByteLen = 2
	hexUnitLen = 4
)

//nolint:gochecknoglobals // not one for each call, whose allocation showed in the compile time
var lazySpec atomic.Pointer[parse.Spec]

func spec() *parse.Spec {
	if known := lazySpec.Load(); known != nil {
		return known
	}
	// Not Store, because From knows the patterns of this package by the one Spec they all have.
	lazySpec.CompareAndSwap(nil, newSpec())
	return lazySpec.Load()
}

func newSpec() *parse.Spec {
	return parse.NewSpec(parse.Spec{
		Syntax: parse.Syntax{
			GroupOpen: '(', GroupClose: ')', Alternate: '|',
			Star: '*', Plus: '+', Quest: '?', Lazy: '?',
			RepeatOpen: '{', RepeatClose: '}',
			GroupExtension:  '?',
			Escape:          escape,
			Extension:       extension,
			Modifier:        modifier,
			LineTerminators: lineTerminatorRanges,
		},
		Rules: ast.Rules{ResetCaptures: true, RejectEmptyIterations: true, LineTerminators: lineTerminatorRanges()},
	})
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
	return options(flag), ok
}

func extension(rest string) (parse.Extension, int) {
	if strings.HasPrefix(rest, ":") {
		return parse.Extension{NonCapturing: true}, 1
	}
	// The longer prefixes come first.
	for _, known := range []struct{ prefix, name string }{
		{"<=", "lookbehind"},
		{"<!", "lookbehind"},
		{"<", "named group"},
		{"=", "lookahead"},
		{"!", "lookahead"},
	} {
		if strings.HasPrefix(rest, known.prefix) {
			return parse.Extension{Unsupported: known.name}, len(known.prefix)
		}
	}
	return parse.Extension{}, 0
}

func escape(c byte, inClass bool) (parse.Escape, bool) {
	if ranges, negate, ok := escapeSet(c); ok {
		return parse.Escape{Kind: parse.EscapeSet, Set: ranges, Negate: negate}, true
	}
	if r, ok := controlCharacter(c); ok {
		return parse.Escape{Kind: parse.EscapeRune, Rune: r}, true
	}
	switch c {
	case '0':
		return reader(nulEscape), true
	case 'c':
		return reader(controlEscape), true
	case 'x':
		return reader(byteEscape), true
	case 'u':
		return reader(unicodeEscape), true
	}
	if inClass {
		if c == 'b' {
			return parse.Escape{Kind: parse.EscapeRune, Rune: '\b'}, true
		}
		return parse.Escape{}, false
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
		return parse.Escape{Kind: parse.EscapeUnsupported, Name: "back reference"}, true
	case c == 'k':
		return parse.Escape{Kind: parse.EscapeUnsupported, Name: "named back reference"}, true
	}
	return parse.Escape{}, false
}

func reader(read func(*parse.Cursor) (rune, error)) parse.Escape {
	return parse.Escape{Kind: parse.EscapeRead, Read: read}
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

func nulEscape(c *parse.Cursor) (rune, error) {
	if next, ok := c.Peek(); ok && '0' <= next && next <= '9' {
		return 0, c.Unsupported("legacy octal escape") //nolint:wrapcheck // already a *re7.SyntaxError
	}
	return 0, nil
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

func unicodeEscape(c *parse.Cursor) (rune, error) {
	high, ok := c.Hex(hexUnitLen)
	if !ok {
		return 'u', nil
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
