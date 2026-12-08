// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package standard

import (
	"strings"
	"unicode"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/parse"
)

func perlClass(c byte) (parse.Escape, bool) {
	var ranges []ast.Range
	switch c {
	case 'd', 'D':
		ranges = []ast.Range{{Lo: '0', Hi: '9'}}
	case 's', 'S':
		ranges = []ast.Range{{Lo: '\t', Hi: '\n'}, {Lo: '\f', Hi: '\r'}, {Lo: ' ', Hi: ' '}}
	case 'w', 'W':
		ranges = wordRanges()
	default:
		return parse.Escape{}, false
	}
	return set(ranges, c < 'a'), true
}

func namedClass(name string) (parse.Escape, bool) {
	name, negate := strings.CutPrefix(name, "^")
	ranges := posixRanges(name)
	if ranges == nil {
		return parse.Escape{}, false
	}
	return set(ranges, negate), true
}

func set(ranges []ast.Range, negate bool) parse.Escape {
	return parse.Escape{Kind: parse.EscapeSet, Set: ranges, FoldSet: folded(ranges), Negate: negate}
}

// folded adds the case variants to ranges of ASCII, as negating the set must come after that.
func folded(ranges []ast.Range) []ast.Range {
	var variants []ast.Range
	for _, r := range ranges {
		for c := r.Lo; c <= r.Hi; c++ {
			for f := unicode.SimpleFold(c); f != c; f = unicode.SimpleFold(f) {
				variants = append(variants, ast.Range{Lo: f, Hi: f})
			}
		}
	}
	return parse.Union(ranges, variants)
}

func wordRanges() []ast.Range {
	return []ast.Range{{Lo: '0', Hi: '9'}, {Lo: 'A', Hi: 'Z'}, {Lo: '_', Hi: '_'}, {Lo: 'a', Hi: 'z'}}
}

func posixRanges(name string) []ast.Range {
	digit, upper, lower := ast.Range{Lo: '0', Hi: '9'}, ast.Range{Lo: 'A', Hi: 'Z'}, ast.Range{Lo: 'a', Hi: 'z'}
	switch name {
	case "alnum":
		return []ast.Range{digit, upper, lower}
	case "alpha":
		return []ast.Range{upper, lower}
	case "ascii":
		return []ast.Range{{Lo: 0, Hi: unicode.MaxASCII}}
	case "blank":
		return []ast.Range{{Lo: '\t', Hi: '\t'}, {Lo: ' ', Hi: ' '}}
	case "cntrl":
		return []ast.Range{{Lo: 0, Hi: ' ' - 1}, {Lo: unicode.MaxASCII, Hi: unicode.MaxASCII}}
	case "digit":
		return []ast.Range{digit}
	case "graph":
		return []ast.Range{{Lo: '!', Hi: '~'}}
	case "lower":
		return []ast.Range{lower}
	case "print":
		return []ast.Range{{Lo: ' ', Hi: '~'}}
	case "punct":
		return []ast.Range{{Lo: '!', Hi: '/'}, {Lo: ':', Hi: '@'}, {Lo: '[', Hi: '`'}, {Lo: '{', Hi: '~'}}
	case "space":
		return []ast.Range{{Lo: '\t', Hi: '\r'}, {Lo: ' ', Hi: ' '}}
	case "upper":
		return []ast.Range{upper}
	case "word":
		return wordRanges()
	case "xdigit":
		return []ast.Range{digit, {Lo: 'A', Hi: 'F'}, {Lo: 'a', Hi: 'f'}}
	}
	return nil
}
