// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package re7

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

	// For the engine's code compiled in this package to inline them.
	_ "unicode/utf16"
	_ "unicode/utf8"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/compile"
	"github.com/tom96da/re7/internal/engine"
	"github.com/tom96da/re7/internal/parse"
	"github.com/tom96da/re7/internal/standard"
)

// Pattern is an expression in a dialect. Dialect packages make them.
type Pattern = parse.Pattern

// Source is a string in the default syntax or a Pattern.
type Source interface {
	string | Pattern
}

// QuoteMeta returns a pattern of the default syntax that matches s itself.
func QuoteMeta(s string) string { return standard.Quote(s) }

// Regexp is safe for concurrent use. A copy of it shares the compiled program.
type Regexp struct {
	source Pattern
	// A pointer, which keeps the hooks of a View that holds the Regexp from going to the heap.
	program *engine.Program
}

// Compile returns a *SyntaxError for an invalid pattern, and wraps ErrUnsupported or ErrTooLarge.
func Compile[S Source](src S) (*Regexp, error) { return build(patternOf(src)) }

// Validate returns why a pattern is not valid, such as a *SyntaxError, without compiling it. A nil result does not
// promise that the pattern compiles, as a valid one can be too large.
func Validate[S Source](src S) error {
	_, _, err := read(patternOf(src))
	return err
}

func patternOf[S Source](src S) Pattern {
	if expr, ok := any(src).(string); ok {
		return standard.Pattern(expr)
	}
	pattern, _ := any(src).(Pattern)
	return pattern
}

// Avoids a copy of the body for each source type.
func build(pattern Pattern) (*Regexp, error) {
	prog, err := program(pattern)
	if err != nil {
		return nil, err
	}
	// Avoids a second allocation, as the program is made together with the Regexp.
	made := new(struct {
		re      Regexp
		program engine.Program
	})
	made.re.source, made.re.program = pattern, &made.program
	engine.Init(&made.program, prog)
	return &made.re, nil
}

func read(pattern Pattern) (*parse.Spec, ast.Tree, error) {
	spec, ok := parse.SpecOf(pattern)
	if !ok {
		return nil, ast.Tree{}, fmt.Errorf("%w: zero Pattern", ErrUnsupported)
	}
	tree, err := parse.Parse(pattern)
	return spec, tree, err //nolint:wrapcheck // the parser's error already names the pattern
}

func program(pattern Pattern) (*engine.Code, error) {
	spec, tree, err := read(pattern)
	if err != nil {
		return nil, err
	}
	prog, err := compile.Compile(&tree, spec.Rules)
	if errors.Is(err, compile.ErrTooLarge) {
		return nil, fmt.Errorf("%w: compile %q", ErrTooLarge, pattern)
	}
	if err != nil {
		return nil, fmt.Errorf("re7: compile %q: %w", pattern, err)
	}
	return prog, nil
}

func MustCompile[S Source](src S) *Regexp {
	re, err := Compile(src)
	if err != nil {
		msg := "re7: Compile(" + quote(fmt.Sprint(src)) + "): " + err.Error()
		panic(msg) //nolint:forbidigo // the panic is what MustCompile is for
	}
	return re
}

// quote writes s in the form that Go's regexp uses in its panic messages.
func quote(s string) string {
	if strconv.CanBackquote(s) {
		return "`" + s + "`"
	}
	return strconv.Quote(s)
}

// Match compiles the pattern on each call.
//
//nolint:revive,nolintlint // revive reports this or the method Match of View, whose names are those of Go's regexp
func Match[S Source](pattern S, b []byte) (bool, error) {
	re, err := Compile(pattern)
	if err != nil {
		return false, err
	}
	return re.Match(b), nil
}

// MatchString compiles the pattern on each call.
func MatchString[S Source](pattern S, s string) (bool, error) {
	re, err := Compile(pattern)
	if err != nil {
		return false, err
	}
	return re.MatchString(s), nil
}

func (re *Regexp) String() string { return re.source.String() }

// Longest makes the searches of re prefer the longest of the leftmost matches, and is not to be called during a search.
func (re *Regexp) Longest() { engine.SetLongest(re.program) }

// LiteralPrefix returns what every match starts with, and whether that is all of the pattern.
func (re *Regexp) LiteralPrefix() (string, bool) {
	return engine.LiteralPrefix(re.program)
}

// MarshalText fails for a pattern of a dialect, as the text is read back in the default syntax.
//
//nolint:revive // the other methods of Regexp have a pointer receiver
func (re *Regexp) MarshalText() ([]byte, error) { return re.AppendText(nil) }

func (re *Regexp) AppendText(b []byte) ([]byte, error) {
	if !standard.Is(re.source) {
		return nil, fmt.Errorf("%w: marshal %q", ErrDialect, re.source)
	}
	return append(b, re.source.String()...), nil
}

// UnmarshalText replaces re, which no search may be using.
func (re *Regexp) UnmarshalText(text []byte) error {
	pattern := standard.Pattern(string(text))
	prog, err := program(pattern)
	if err != nil {
		return err
	}
	re.source = pattern
	re.program = new(engine.Program)
	engine.Init(re.program, prog)
	return nil
}

// Pattern returns what re was compiled from.
func (re *Regexp) Pattern() Pattern { return re.source }

// Program is for the dialect packages of this module. Nothing can be done with it outside the module.
func (re *Regexp) Program() *engine.Program { return re.program }

// NumSubexp returns the number of capturing groups, not counting group 0.
func (re *Regexp) NumSubexp() int { return engine.NumGroups(re.program) }

// SubexpNames is indexed by group number, with "" for group 0 and for unnamed groups.
func (re *Regexp) SubexpNames() []string {
	names := engine.Names(re.program)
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
	return slices.Index(engine.Names(re.program), name)
}
