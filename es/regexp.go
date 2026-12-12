// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"strings"

	"github.com/tom96da/re7"
	"github.com/tom96da/re7/internal/engine"
	"github.com/tom96da/re7/internal/parse"
)

// Regexp is a regular expression object of ECMAScript. It keeps its own lastIndex, so it is not for use by
// several goroutines at once. Make one for each with From, which shares the compiled expression.
type Regexp struct {
	re        *re7.Regexp
	source    string
	flags     Flag
	lastIndex int
	// Avoids allocating the positions of each match, as a Regexp is used by one goroutine at a time.
	scratch []int
	// The distinct names of the groups in order, with the numbers of the groups that have each.
	groups []namedGroup
}

type namedGroup struct {
	name    string
	numbers []int
}

// RegExp is the function RegExp of ECMAScript, with the flags as a string.
func RegExp(pattern, flags string) (*Regexp, error) {
	set, err := ParseFlags(flags)
	if err != nil {
		return nil, err
	}
	return Compile(pattern, set)
}

func Compile(expr string, flags ...Flag) (*Regexp, error) {
	set := union(flags)
	if set.has(Unicode) && set.has(UnicodeSets) {
		return nil, &FlagError{Flags: letters(set), Msg: "flags u and v together"}
	}
	re, err := re7.Compile(Pattern(expr, flags...))
	if err != nil {
		return nil, err //nolint:wrapcheck // re7.Compile already adds the context
	}
	return newRegexp(re, expr, union(flags)), nil
}

// RegExpLiteral makes a Regexp of a regular expression literal such as /a+/g.
func RegExpLiteral(literal string) (*Regexp, error) {
	body, flags, err := splitLiteral(literal)
	if err != nil {
		return nil, err
	}
	return RegExp(body, flags)
}

// splitLiteral returns what is between the slashes of a literal and what follows the last one.
func splitLiteral(literal string) (string, string, error) {
	fail := func(position int, msg string) (string, string, error) {
		return "", "", &re7.SyntaxError{Pattern: literal, Offset: position, Msg: msg}
	}
	if !strings.HasPrefix(literal, "/") {
		return fail(0, "a literal starts with /")
	}
	inClass, escaped := false, false
	for i, c := range literal[1:] {
		offset := i + 1
		switch {
		case isLineTerminator(c):
			return fail(offset, "a literal has no line terminator")
		case escaped:
			escaped = false
		case c == '\\':
			escaped = true
		case c == '[':
			inClass = true
		case c == ']':
			inClass = false
		case c == '/' && !inClass && offset == 1:
			return fail(offset, "a literal has an expression")
		case c == '/' && !inClass:
			return literal[1:offset], literal[offset+1:], nil
		}
	}
	return fail(len(literal), "a literal ends with /")
}

func isLineTerminator(c rune) bool { return c == '\n' || c == '\r' || c == 0x2028 || c == 0x2029 }

// From makes a Regexp of a re7.Regexp from a Pattern of this package, or returns false. Its lastIndex is 0.
func From(re *re7.Regexp) (*Regexp, bool) {
	definition, ok := parse.SpecOf(re.Pattern())
	if !ok || !isSpec(definition) {
		return nil, false
	}
	flags := Flag(parse.SettingsOf(re.Pattern())) //nolint:gosec // NewPattern got it from a Flag
	return newRegexp(re, re.String(), flags), true
}

func isSpec(definition *parse.Spec) bool {
	for i := range lazySpecs {
		if definition == lazySpecs[i].Load() {
			return true
		}
	}
	return false
}

func newRegexp(re *re7.Regexp, source string, flags Flag) *Regexp {
	r := &Regexp{re: re, source: source, flags: flags}
	for number, name := range engine.Names(re.Program()) {
		if name == "" {
			continue
		}
		found := false
		for i := range r.groups {
			if r.groups[i].name == name {
				r.groups[i].numbers = append(r.groups[i].numbers, number)
				found = true
			}
		}
		if !found {
			r.groups = append(r.groups, namedGroup{name: name, numbers: []int{number}})
		}
	}
	return r
}

// Clone makes a Regexp of the same expression, whose lastIndex is 0. Without flags it keeps those of r, and with
// them it has just these. It shares the compiled expression unless the flags change what matches.
func (r *Regexp) Clone(flags ...Flag) (*Regexp, error) {
	if len(flags) == 0 {
		return newRegexp(r.re, r.source, r.flags), nil
	}
	set := union(flags)
	if set&matching == r.flags&matching {
		return newRegexp(r.re, r.source, set), nil
	}
	return Compile(r.source, set)
}

// Regexp returns the re7.Regexp that matches for r, which has the methods of Go's regexp.
func (r *Regexp) Regexp() *re7.Regexp { return r.re }

// Source is the expression as it can be written between slashes.
func (r *Regexp) Source() string { return escapeSource(r.source) }

// Flags returns the flags as ECMAScript writes them.
func (r *Regexp) Flags() string { return letters(r.flags) }

func (r *Regexp) Global() bool      { return r.flags.has(Global) }
func (r *Regexp) IgnoreCase() bool  { return r.flags.has(IgnoreCase) }
func (r *Regexp) Multiline() bool   { return r.flags.has(Multiline) }
func (r *Regexp) DotAll() bool      { return r.flags.has(DotAll) }
func (r *Regexp) UnicodeSets() bool { return r.flags.has(UnicodeSets) }
func (r *Regexp) Unicode() bool     { return r.flags.has(Unicode) }
func (r *Regexp) Sticky() bool      { return r.flags.has(Sticky) }
func (r *Regexp) HasIndices() bool  { return r.flags.has(HasIndices) }

// LastIndex is where the next match starts, if the Regexp is global or sticky.
func (r *Regexp) LastIndex() int { return r.lastIndex }

// SetLastIndex treats a negative index as 0.
func (r *Regexp) SetLastIndex(index int) { r.lastIndex = max(index, 0) }

// String returns the Regexp as a literal.
func (r *Regexp) String() string { return "/" + r.Source() + "/" + r.Flags() }
