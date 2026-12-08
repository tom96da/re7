// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package re7

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"unsafe"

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
	source Pattern
	prog   *engine.Prog
	pool   sync.Pool // Pool of *engine.Machine, so that matching does not allocate.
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
	prog, err := engine.Compile(tree, spec.Rules)
	if errors.Is(err, engine.ErrTooLarge) {
		return nil, fmt.Errorf("re7: compile %q: %w", pattern, ErrTooLarge)
	}
	if err != nil {
		return nil, fmt.Errorf("re7: compile %q: %w", pattern, err)
	}
	return &Regexp{source: pattern, prog: prog}, nil
}

func (re *Regexp) String() string { return re.source.String() }

// Pattern returns what re was compiled from.
func (re *Regexp) Pattern() Pattern { return re.source }

// NumSubexp returns the number of capturing groups, not counting group 0.
func (re *Regexp) NumSubexp() int { return re.prog.NumGroups }

// MatchString reports whether s contains a match anywhere.
func (re *Regexp) MatchString(s string) bool { return match(re, view(s)) }

// FindStringIndex returns the start and end of the leftmost match in s, or nil.
func (re *Regexp) FindStringIndex(s string) []int {
	m := re.acquire()
	defer re.pool.Put(m)
	if !engine.Exec(re.prog, m, view(s), 0) {
		return nil
	}
	return slices.Clone(m.Caps()[:2])
}

// FindStringSubmatchIndex returns the start and end of the leftmost match and of each capturing group,
// as pairs, with -1 for a group that did not take part. It returns nil when there is no match.
func (re *Regexp) FindStringSubmatchIndex(s string) []int {
	return re.FindStringSubmatchIndexFrom(s, 0)
}

// FindStringSubmatchIndexFrom is FindStringSubmatchIndex for a match that starts at byte offset from or later.
func (re *Regexp) FindStringSubmatchIndexFrom(s string, from int) []int {
	return submatchIndex(re, view(s), from)
}

// MatchLatin1 is MatchString for Latin-1 text.
func (re *Regexp) MatchLatin1(b []byte) bool { return match(re, latin1(b)) }

// FindLatin1SubmatchIndexFrom is FindStringSubmatchIndexFrom for Latin-1 text.
func (re *Regexp) FindLatin1SubmatchIndexFrom(b []byte, from int) []int {
	return submatchIndex(re, latin1(b), from)
}

// MatchUTF16 is MatchString for UTF-16 text, in which a surrogate pair is read as one code point.
func (re *Regexp) MatchUTF16(u []uint16) bool { return match(re, u) }

// FindUTF16SubmatchIndexFrom is FindStringSubmatchIndexFrom for UTF-16 text, with positions in code units.
func (re *Regexp) FindUTF16SubmatchIndexFrom(u []uint16, from int) []int {
	return submatchIndex(re, u, from)
}

// Not methods that choose by the encoding at run time, which would link the code of all of them
// into a program that uses one.
func match[T engine.Unit](re *Regexp, s []T) bool {
	m := re.acquire()
	ok := engine.Exec(re.prog, m, s, 0)
	re.pool.Put(m)
	return ok
}

func submatchIndex[T engine.Unit](re *Regexp, s []T, from int) []int {
	m := re.acquire()
	defer re.pool.Put(m)
	if !engine.Exec(re.prog, m, s, from) {
		return nil
	}
	return slices.Clone(m.Caps())
}

// view reads s as bytes without copying it.
func view(s string) []byte {
	// Not a copy, which would allocate. Matching neither changes nor keeps its input.
	return unsafe.Slice(unsafe.StringData(s), len(s)) //nolint:gosec // the bytes are only read
}

func latin1(b []byte) []engine.Latin1 {
	// Not a copy, which would allocate. The two types have the same layout.
	return *(*[]engine.Latin1)(unsafe.Pointer(&b)) //nolint:gosec // the bytes are only read
}

func (re *Regexp) acquire() *engine.Machine {
	if m, ok := re.pool.Get().(*engine.Machine); ok {
		return m
	}
	return engine.NewMachine(re.prog)
}
