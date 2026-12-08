// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package standard

import (
	"strings"
	"sync"
	"unicode"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/parse"
)

type property struct {
	set, folded []ast.Range
}

// Nothing changes a property once it is stored.
//
//nolint:gochecknoglobals // avoids building the ranges of a property for each pattern
var lazyProperties sync.Map

func propertyEscape(negated bool) parse.Escape {
	return parse.Escape{Kind: parse.EscapeReadSet, ReadSet: func(c *parse.Cursor) (parse.Escape, error) {
		name, ok := propertyName(c)
		negate := negated
		if rest, found := strings.CutPrefix(name, "^"); found {
			name, negate = rest, !negate
		}
		name = canonicalName(name)
		// Unicode has no table of the assigned characters, only one of the others.
		if name == "Assigned" {
			name, negate = "Cn", !negate
		}
		found, known := propertyOf(name)
		if !ok || !known {
			return parse.Escape{}, c.Fail("invalid character class range")
		}
		return parse.Escape{Set: found.set, FoldSet: found.folded, Negate: negate}, nil
	}}
}

func propertyName(c *parse.Cursor) (string, bool) {
	braced := c.Eat("{")
	for start := c.Pos(); ; {
		name := c.Since(start)
		if braced && c.Eat("}") || !braced && name != "" {
			return name, true
		}
		if _, ok := c.Peek(); !ok {
			return "", false
		}
		c.CodePoint()
	}
}

// canonicalName spells a name so that case, spaces, hyphens and underscores do not matter.
func canonicalName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r == '_' || r == '-' || r == ' ' {
			return -1
		}
		return unicode.ToLower(r)
	}, name)
	if name != "" && 'a' <= name[0] && name[0] <= 'z' {
		return strings.ToUpper(name[:1]) + name[1:]
	}
	return name
}

func propertyOf(name string) (property, bool) {
	if known, ok := lazyProperties.Load(name); ok {
		return known.(property), true //nolint:forcetypeassert // only this function stores
	}
	built, ok := buildProperty(name)
	if !ok {
		return property{}, false
	}
	stored, _ := lazyProperties.LoadOrStore(name, built)
	return stored.(property), true //nolint:forcetypeassert // only this function stores
}

func buildProperty(name string) (property, bool) {
	switch name {
	case "Any":
		all := []ast.Range{{Lo: 0, Hi: unicode.MaxRune}}
		return property{set: all, folded: all}, true
	case "Ascii":
		ascii := []ast.Range{{Lo: 0, Hi: unicode.MaxASCII}}
		return property{set: ascii, folded: folded(ascii)}, true
	case "Lc":
		name = "LC"
	}
	if found, ok := tableProperty(name, unicode.Categories, unicode.FoldCategory, unicode.CategoryAliases); ok {
		return found, true
	}
	return tableProperty(name, unicode.Scripts, unicode.FoldScript, nil)
}

func tableProperty(
	name string, tables, folds map[string]*unicode.RangeTable, aliases map[string]string,
) (property, bool) {
	key, ok := tableKey(name, tables, aliases)
	if !ok {
		return property{}, false
	}
	ranges := parse.FromTable(tables[key])
	out := property{set: ranges, folded: ranges}
	if fold := folds[key]; fold != nil {
		out.folded = parse.Union(ranges, parse.FromTable(fold))
	}
	return out, true
}

// tableKey finds the key that name spells, which may be a canonical spelling or an alias.
func tableKey(name string, tables map[string]*unicode.RangeTable, aliases map[string]string) (string, bool) {
	if _, ok := tables[name]; ok {
		return name, true
	}
	for key := range tables {
		if canonicalName(key) == name {
			return key, true
		}
	}
	for alias, key := range aliases {
		if canonicalName(alias) == name {
			return key, true
		}
	}
	return "", false
}
