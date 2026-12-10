// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"sync"
	"unicode"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/parse"
	"github.com/tom96da/re7/internal/ucd"
)

type propertyKind uint8

const (
	kindCategory propertyKind = iota
	kindScript
	kindScriptExtensions
	kindBinary
	kindStrings
)

// propertyKey holds the long name, so that the other names of a property share its ranges.
type propertyKey struct {
	kind    propertyKind
	name    string
	negated bool
}

// Nothing changes the ranges of a property once they are stored.
//
//nolint:gochecknoglobals // not built for each pattern, which showed in the compile time
var lazyPropertyRanges sync.Map

// property reads what follows \p.
func property(c *parse.Cursor) (parse.Escape, error) { return readProperty(c, false, false) }

// notProperty reads what follows \P.
func notProperty(c *parse.Cursor) (parse.Escape, error) { return readProperty(c, true, false) }

// setsProperty reads what follows \p with the v flag, which can name a property of strings.
func setsProperty(c *parse.Cursor) (parse.Escape, error) { return readProperty(c, false, true) }

// notSetsProperty reads what follows \P with the v flag.
func notSetsProperty(c *parse.Cursor) (parse.Escape, error) { return readProperty(c, true, true) }

// A negated property is complemented here, as negating the class would come after case is ignored.
func readProperty(c *parse.Cursor, negated, ofStrings bool) (parse.Escape, error) {
	named, ok := c.Property()
	if ok {
		var key propertyKey
		if key, ok = resolve(named, ofStrings); ok {
			if key.kind == kindStrings && negated {
				return parse.Escape{}, c.Fail("negated property of strings") //nolint:wrapcheck // a *re7.SyntaxError
			}
			key.negated = negated
			return parse.Escape{Set: rangesOf(key), Strings: stringsOf(key)}, nil
		}
	}
	return parse.Escape{}, c.Fail("invalid property name") //nolint:wrapcheck // already a *re7.SyntaxError
}

func stringsOf(key propertyKey) []string {
	if key.kind != kindStrings {
		return nil
	}
	_, held, _ := ucd.OfStrings(key.name)
	return held
}

func rangesOf(key propertyKey) []ast.Range {
	if known, ok := lazyPropertyRanges.Load(key); ok {
		return known.([]ast.Range) //nolint:forcetypeassert // only this function stores
	}
	ranges := buildRanges(key)
	// Keeps all the patterns sharing the ranges that came first.
	stored, _ := lazyPropertyRanges.LoadOrStore(key, ranges)
	return stored.([]ast.Range) //nolint:forcetypeassert // only this function stores
}

func buildRanges(key propertyKey) []ast.Range {
	if key.negated {
		key.negated = false
		return parse.Complement(rangesOf(key))
	}
	switch key.kind {
	case kindCategory:
		return parse.FromTable(unicode.Categories[key.name])
	case kindScript:
		return scriptRanges(key.name)
	case kindScriptExtensions:
		return scriptExtensions(key.name)
	case kindBinary:
		return binaryRanges(key.name)
	case kindStrings:
		chars, _, _ := ucd.OfStrings(key.name)
		return chars
	}
	return nil
}

func resolve(named parse.Property, ofStrings bool) (propertyKey, bool) {
	if !named.HasValue {
		if key, ok := category(named.Name); ok {
			return key, true
		}
		if _, _, ok := ucd.OfStrings(named.Name); ok && ofStrings {
			return propertyKey{kind: kindStrings, name: named.Name}, true
		}
		return binaryProperty(named.Name)
	}
	switch named.Name {
	case "General_Category", "gc":
		return category(named.Value)
	case "Script", "sc":
		return script(kindScript, named.Value)
	case "Script_Extensions", "scx":
		return script(kindScriptExtensions, named.Value)
	}
	return propertyKey{}, false
}

func category(name string) (propertyKey, bool) {
	if short, ok := unicode.CategoryAliases[name]; ok {
		name = short
	}
	_, ok := unicode.Categories[name]
	return propertyKey{kind: kindCategory, name: name}, ok
}

func binaryProperty(name string) (propertyKey, bool) {
	if long, ok := ucd.PropertyName(name); ok {
		name = long
	}
	return propertyKey{kind: kindBinary, name: name}, isBinaryProperty(name)
}

func script(kind propertyKind, name string) (propertyKey, bool) {
	if long, ok := ucd.ScriptName(name); ok {
		name = long
	}
	// ECMAScript allows no script of the database that no character has.
	_, ok := unicode.Scripts[name]
	return propertyKey{kind: kind, name: name}, ok || name == "Unknown"
}

func binaryRanges(name string) []ast.Range {
	switch name {
	case "Any":
		return []ast.Range{{Lo: 0, Hi: unicode.MaxRune}}
	case "ASCII":
		return []ast.Range{{Lo: 0, Hi: unicode.MaxASCII}}
	case "Assigned":
		return rangesOf(propertyKey{kind: kindCategory, name: "Cn", negated: true})
	}
	if table, ok := unicode.Properties[name]; ok {
		return parse.FromTable(table)
	}
	set, _ := ucd.Binary(name)
	return set
}

func scriptRanges(name string) []ast.Range {
	if name == "Unknown" {
		assigned := make([][]ast.Range, 0, len(unicode.Scripts))
		for _, table := range unicode.Scripts {
			assigned = append(assigned, parse.FromTable(table))
		}
		return parse.Complement(parse.Union(assigned...))
	}
	return parse.FromTable(unicode.Scripts[name])
}

func scriptExtensions(name string) []ast.Range {
	// The characters of the script that have no list of their own, and those whose list names it.
	own := rangesOf(propertyKey{kind: kindScript, name: name})
	alone := parse.Complement(parse.Union(parse.Complement(own), ucd.ListedExtensions()))
	listed, _ := ucd.ScriptExtension(name)
	return parse.Union(alone, listed)
}

// isBinaryProperty reports whether name is the long name of a binary property that ECMAScript allows.
func isBinaryProperty(name string) bool {
	switch name {
	case "ASCII", "ASCII_Hex_Digit", "Alphabetic", "Any", "Assigned", "Bidi_Control", "Bidi_Mirrored",
		"Case_Ignorable", "Cased", "Changes_When_Casefolded", "Changes_When_Casemapped",
		"Changes_When_Lowercased", "Changes_When_NFKC_Casefolded", "Changes_When_Titlecased",
		"Changes_When_Uppercased", "Dash", "Default_Ignorable_Code_Point", "Deprecated", "Diacritic",
		"Emoji", "Emoji_Component", "Emoji_Modifier", "Emoji_Modifier_Base", "Emoji_Presentation",
		"Extended_Pictographic", "Extender", "Grapheme_Base", "Grapheme_Extend", "Hex_Digit",
		"IDS_Binary_Operator", "IDS_Trinary_Operator", "ID_Continue", "ID_Start", "Ideographic",
		"Join_Control", "Logical_Order_Exception", "Lowercase", "Math", "Noncharacter_Code_Point",
		"Pattern_Syntax", "Pattern_White_Space", "Quotation_Mark", "Radical", "Regional_Indicator",
		"Sentence_Terminal", "Soft_Dotted", "Terminal_Punctuation", "Unified_Ideograph", "Uppercase",
		"Variation_Selector", "White_Space", "XID_Continue", "XID_Start":
		return true
	}
	return false
}
