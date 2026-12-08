// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import "github.com/tom96da/re7/internal/ast"

func digitRanges() []ast.Range { return []ast.Range{{Lo: '0', Hi: '9'}} }

func wordRanges() []ast.Range {
	return []ast.Range{{Lo: '0', Hi: '9'}, {Lo: 'A', Hi: 'Z'}, {Lo: '_', Hi: '_'}, {Lo: 'a', Hi: 'z'}}
}

// foldedWordRanges adds the characters that are word characters only by a case variant.
func foldedWordRanges() []ast.Range {
	return append(wordRanges(), ast.Range{Lo: '\u017f', Hi: '\u017f'}, ast.Range{Lo: '\u212a', Hi: '\u212a'})
}

// spaceRanges is ECMAScript's WhiteSpace and LineTerminator.
func spaceRanges() []ast.Range {
	return []ast.Range{
		{Lo: '\t', Hi: '\r'},
		{Lo: ' ', Hi: ' '},
		{Lo: '\u00a0', Hi: '\u00a0'},
		{Lo: '\u1680', Hi: '\u1680'},
		{Lo: '\u2000', Hi: '\u200a'},
		{Lo: '\u2028', Hi: '\u2029'},
		{Lo: '\u202f', Hi: '\u202f'},
		{Lo: '\u205f', Hi: '\u205f'},
		{Lo: '\u3000', Hi: '\u3000'},
		{Lo: '\ufeff', Hi: '\ufeff'},
	}
}

func lineTerminatorRanges() []ast.Range {
	return []ast.Range{{Lo: '\n', Hi: '\n'}, {Lo: '\r', Hi: '\r'}, {Lo: '\u2028', Hi: '\u2029'}}
}

func escapeSet(c byte) ([]ast.Range, bool, bool) {
	var ranges []ast.Range
	switch c {
	case 'd', 'D':
		ranges = digitRanges()
	case 'w', 'W':
		ranges = wordRanges()
	case 's', 'S':
		ranges = spaceRanges()
	default:
		return nil, false, false
	}
	return ranges, c < 'a', true
}
