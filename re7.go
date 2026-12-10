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

	"github.com/tom96da/re7/internal/compile"
	"github.com/tom96da/re7/internal/engine"
	"github.com/tom96da/re7/internal/parse"
	"github.com/tom96da/re7/internal/standard"
)

// Pattern is an expression in a dialect. Dialect packages make them, as in es.Pattern.
type Pattern = parse.Pattern

// Source is what Compile accepts, a string in the default syntax or a Pattern.
type Source interface {
	string | Pattern
}

// QuoteMeta returns a pattern of the default syntax that matches s itself.
func QuoteMeta(s string) string { return standard.Quote(s) }

// Regexp is safe for concurrent use.
type Regexp struct {
	source  Pattern
	program engine.Program
}

// Compile returns a *SyntaxError for an invalid pattern, and wraps ErrUnsupported or ErrTooLarge.
func Compile[S Source](src S) (*Regexp, error) {
	if expr, ok := any(src).(string); ok {
		return build(standard.Pattern(expr))
	}
	pattern, _ := any(src).(Pattern)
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
	prog, err := compile.Compile(&tree, spec.Rules)
	if errors.Is(err, compile.ErrTooLarge) {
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
