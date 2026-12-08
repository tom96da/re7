// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package re7

import (
	"errors"
	"fmt"
	"slices"

	// For the engine's code compiled in this package to inline them.
	_ "unicode/utf16"
	_ "unicode/utf8"

	"github.com/tom96da/re7/internal/engine"
	"github.com/tom96da/re7/internal/parse"
)

// Pattern is an expression in a dialect. Dialect packages make them, as in es.Pattern.
type Pattern = parse.Pattern

// Source is what Compile accepts, a string in the default syntax or a Pattern.
type Source interface {
	string | Pattern
}

// Regexp is safe for concurrent use.
type Regexp struct {
	source  Pattern
	program engine.Program
}

// Compile returns a *SyntaxError for an invalid pattern, and wraps ErrUnsupported or ErrTooLarge.
// The default syntax is not implemented yet, so a string source gives ErrUnsupported.
func Compile[S Source](src S) (*Regexp, error) {
	pattern, ok := any(src).(Pattern)
	if !ok {
		return nil, fmt.Errorf("re7: default syntax: %w", ErrUnsupported)
	}
	return build(pattern)
}

// build is apart from Compile so that its body is not instantiated for each source type.
func build(pattern Pattern) (*Regexp, error) {
	spec, ok := parse.SpecOf(pattern)
	if !ok {
		return nil, fmt.Errorf("re7: zero Pattern: %w", ErrUnsupported)
	}
	tree, err := parse.Parse(pattern)
	if err != nil {
		return nil, err //nolint:wrapcheck // the parser's error already names the pattern
	}
	prog, err := engine.Compile(&tree, spec.Rules)
	if errors.Is(err, engine.ErrTooLarge) {
		return nil, fmt.Errorf("re7: compile %q: %w", pattern, ErrTooLarge)
	}
	if err != nil {
		return nil, fmt.Errorf("re7: compile %q: %w", pattern, err)
	}
	re := &Regexp{source: pattern}
	engine.Init(&re.program, prog)
	return re, nil
}

func (re *Regexp) String() string { return re.source.String() }

// Pattern returns what re was compiled from.
func (re *Regexp) Pattern() Pattern { return re.source }

// Program is for the dialect packages of this module. Nothing can be done with it outside the module.
func (re *Regexp) Program() *engine.Program { return &re.program }

// NumSubexp returns the number of capturing groups, not counting group 0.
func (re *Regexp) NumSubexp() int { return engine.NumGroups(&re.program) }

// SubexpNames is indexed by group number, with "" for group 0 and for unnamed groups.
func (re *Regexp) SubexpNames() []string {
	names := engine.Names(&re.program)
	if names == nil {
		return make([]string, re.NumSubexp()+1)
	}
	// What the caller changes does not reach other users of re.
	return slices.Clone(names)
}

// SubexpIndex returns the number of the first group with the name, or -1.
func (re *Regexp) SubexpIndex(name string) int {
	if name == "" {
		return -1
	}
	return slices.Index(engine.Names(&re.program), name)
}

// MatchString reports whether s contains a match anywhere.
func (re *Regexp) MatchString(s string) bool { return engine.Match(&re.program, engine.Bytes(s)) }

// FindStringIndex returns the start and end of the leftmost match in s, or nil.
func (re *Regexp) FindStringIndex(s string) []int {
	return engine.Index(&re.program, engine.Bytes(s), 0)
}

// FindStringSubmatchIndex returns start and end pairs of the match and groups in s, -1 for an unused group,
// or nil.
func (re *Regexp) FindStringSubmatchIndex(s string) []int {
	return engine.SubmatchIndex(&re.program, engine.Bytes(s), 0)
}

// MatchLatin1 reports whether b, read as Latin-1, contains a match anywhere.
func (re *Regexp) MatchLatin1(b []byte) bool { return engine.Match(&re.program, engine.Latin1Units(b)) }

// FindLatin1SubmatchIndex returns start and end pairs of the match and groups in b, read as Latin-1,
// -1 for an unused group, or nil.
func (re *Regexp) FindLatin1SubmatchIndex(b []byte) []int {
	return engine.SubmatchIndex(&re.program, engine.Latin1Units(b), 0)
}

// MatchUTF16 reports whether u contains a match anywhere.
func (re *Regexp) MatchUTF16(u []uint16) bool { return engine.Match(&re.program, u) }

// FindUTF16SubmatchIndex returns start and end pairs, in code units, of the match and groups in u,
// -1 for an unused group, or nil.
func (re *Regexp) FindUTF16SubmatchIndex(u []uint16) []int {
	return engine.SubmatchIndex(&re.program, u, 0)
}
