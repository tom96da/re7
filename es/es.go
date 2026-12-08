// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

// Package es is the ECMAScript dialect of re7.
package es

import (
	"fmt"
	"strings"

	"github.com/tom96da/re7"
	"github.com/tom96da/re7/internal/engine"
	"github.com/tom96da/re7/internal/parse"
)

// Flag changes how a pattern matches.
type Flag uint8

const (
	IgnoreCase Flag = 1 << iota // The i flag.
	Multiline                   // The m flag.
	DotAll                      // The s flag.
	Unicode                     // The u flag. Without it a match in a string can split a 4-byte character.
)

const (
	I = IgnoreCase
	M = Multiline
	S = DotAll
	U = Unicode
)

func (f Flag) has(flag Flag) bool { return f&flag != 0 }

type flagLetter struct {
	flag   Flag
	letter rune
}

// flagLetters is in ECMAScript's canonical order.
func flagLetters() []flagLetter {
	return []flagLetter{{IgnoreCase, 'i'}, {Multiline, 'm'}, {DotAll, 's'}, {Unicode, 'u'}}
}

type Regexp struct {
	*re7.Regexp

	flags Flag
}

// Pattern is an ECMAScript expression for re7.Compile.
func Pattern(expr string, flags ...Flag) re7.Pattern {
	set := union(flags)
	return parse.NewPattern(expr, spec(set.has(Unicode)), options(set), uint32(set))
}

// Compile reads expr as ECMAScript and prepares it for matching.
func Compile(expr string, flags ...Flag) (*Regexp, error) {
	re, err := re7.Compile(Pattern(expr, flags...))
	if err != nil {
		return nil, err //nolint:wrapcheck // re7.Compile already adds the context
	}
	return &Regexp{Regexp: re, flags: union(flags)}, nil
}

func union(flags []Flag) Flag {
	var set Flag
	for _, f := range flags {
		set |= f
	}
	return set
}

// From returns the ECMAScript view of a Regexp that was compiled from a Pattern of this package,
// or false for any other.
func From(re *re7.Regexp) (*Regexp, bool) {
	definition, ok := parse.SpecOf(re.Pattern())
	if !ok || definition != lazySpec.Load() && definition != lazyUnicodeSpec.Load() {
		return nil, false
	}
	flags := Flag(parse.SettingsOf(re.Pattern())) //nolint:gosec // NewPattern got it from a Flag
	return &Regexp{Regexp: re, flags: flags}, true
}

// FindStringSubmatchIndexFrom is limited to matches at byte offset from or later, but ^ and \b see all of s.
// It returns start and end pairs of the match and groups, -1 for an unused group, or nil.
func (re *Regexp) FindStringSubmatchIndexFrom(s string, from int) []int {
	return engine.SubmatchIndex(re.Program(), engine.Bytes(s), from)
}

// FindLatin1SubmatchIndexFrom is limited to matches at offset from or later, but ^ and \b see all of b.
// It returns start and end pairs of the match and groups, -1 for an unused group, or nil.
func (re *Regexp) FindLatin1SubmatchIndexFrom(b []byte, from int) []int {
	return engine.SubmatchIndex(re.Program(), engine.Latin1Units(b), from)
}

// FindUTF16SubmatchIndexFrom is limited to matches at offset from or later, but ^ and \b see all of u.
// It returns start and end pairs, in code units, of the match and groups, -1 for an unused group, or nil.
func (re *Regexp) FindUTF16SubmatchIndexFrom(u []uint16, from int) []int {
	return engine.SubmatchIndex(re.Program(), u, from)
}

// AppendStringSubmatchIndex appends start and end pairs of the match and groups from offset from on to dst,
// -1 for an unused group, and reports whether there is a match.
func (re *Regexp) AppendStringSubmatchIndex(dst []int, s string, from int) ([]int, bool) {
	return engine.AppendSubmatchIndex(dst, re.Program(), engine.Bytes(s), from)
}

// AppendLatin1SubmatchIndex appends start and end pairs of the match and groups in b, read as Latin-1,
// from offset from on to dst, -1 for an unused group, and reports whether there is a match.
func (re *Regexp) AppendLatin1SubmatchIndex(dst []int, b []byte, from int) ([]int, bool) {
	return engine.AppendSubmatchIndex(dst, re.Program(), engine.Latin1Units(b), from)
}

// AppendUTF16SubmatchIndex appends start and end pairs, in code units, of the match and groups in u from
// offset from on to dst, -1 for an unused group, and reports whether there is a match.
func (re *Regexp) AppendUTF16SubmatchIndex(dst []int, u []uint16, from int) ([]int, bool) {
	return engine.AppendSubmatchIndex(dst, re.Program(), u, from)
}

// Flags returns the flags as ECMAScript writes them.
func (re *Regexp) Flags() string {
	var out []rune
	for _, f := range flagLetters() {
		if re.flags.has(f.flag) {
			out = append(out, f.letter)
		}
	}
	return string(out)
}

// FlagError describes a flag string that ParseFlags rejects.
type FlagError struct {
	Flags string
	Msg   string
	Err   error // The cause, which may be nil.
}

func (e *FlagError) Error() string { return fmt.Sprintf("re7: invalid flags %q: %s", e.Flags, e.Msg) }

func (e *FlagError) Unwrap() error { return e.Err }

// ParseFlags reads flags as ECMAScript writes them, for flags known only at run time.
// It returns a *FlagError.
func ParseFlags(flags string) (Flag, error) {
	var set Flag
	for _, c := range flags {
		flag, ok := flagOf(c)
		switch {
		case !ok && strings.ContainsRune("dgvy", c):
			return 0, &FlagError{Flags: flags, Msg: "flag " + string(c) + " is not supported yet", Err: re7.ErrUnsupported}
		case !ok:
			return 0, &FlagError{Flags: flags, Msg: "unknown flag " + string(c)}
		case set.has(flag):
			return 0, &FlagError{Flags: flags, Msg: "repeated flag " + string(c)}
		}
		set |= flag
	}
	return set, nil
}

func flagOf(c rune) (Flag, bool) {
	for _, f := range flagLetters() {
		if f.letter == c {
			return f.flag, true
		}
	}
	return 0, false
}
