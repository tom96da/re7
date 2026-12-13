// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

// Package es is the ECMAScript dialect of re7.
package es

import (
	"fmt"

	"github.com/tom96da/re7"
	"github.com/tom96da/re7/internal/parse"
)

// Flag changes how a pattern matches, or how a Regexp is used.
type Flag uint8

const (
	IgnoreCase  Flag = 1 << iota // The i flag.
	Multiline                    // The m flag.
	DotAll                       // The s flag.
	Unicode                      // The u flag. Without it a match in a string can split a 4-byte character.
	Global                       // The g flag.
	Sticky                       // The y flag.
	HasIndices                   // The d flag.
	UnicodeSets                  // The v flag, which reads a class as a set that has operations and strings.
)

const (
	I = IgnoreCase
	M = Multiline
	S = DotAll
	U = Unicode
	G = Global
	Y = Sticky
	D = HasIndices
	V = UnicodeSets
)

// matching is the flags that change what a pattern matches.
const matching = IgnoreCase | Multiline | DotAll | Unicode | UnicodeSets

func (f Flag) has(flag Flag) bool { return f&flag != 0 }

type flagLetter struct {
	flag   Flag
	letter rune
}

// flagLetters is in ECMAScript's canonical order.
func flagLetters() []flagLetter {
	return []flagLetter{
		{HasIndices, 'd'},
		{Global, 'g'},
		{IgnoreCase, 'i'},
		{Multiline, 'm'},
		{DotAll, 's'},
		{Unicode, 'u'},
		{UnicodeSets, 'v'},
		{Sticky, 'y'},
	}
}

// Pattern marks expr as ECMAScript, which would otherwise be read in the default syntax.
func Pattern(expr string, flags ...Flag) re7.Pattern {
	set := union(flags)
	return parse.NewPattern(expr, spec(grammarOf(set)), options(set), uint32(set))
}

func union(flags []Flag) Flag {
	var set Flag
	for _, f := range flags {
		set |= f
	}
	return set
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
		case !ok:
			return 0, &FlagError{Flags: flags, Msg: "unknown flag " + string(c)}
		case set.has(flag):
			return 0, &FlagError{Flags: flags, Msg: "repeated flag " + string(c)}
		}
		set |= flag
	}
	if exclusive(set) {
		return 0, &FlagError{Flags: flags, Msg: "flags u and v together"}
	}
	return set, nil
}

func exclusive(set Flag) bool { return set.has(Unicode) && set.has(UnicodeSets) }

// checkSettings is the Check of every Spec of this package.
func checkSettings(settings uint32) error {
	if set := Flag(settings); exclusive(set) { //nolint:gosec // NewPattern got it from a Flag
		return &FlagError{Flags: letters(set), Msg: "flags u and v together"}
	}
	return nil
}

// letters writes the flags as ECMAScript does.
func letters(set Flag) string {
	var out []rune
	for _, f := range flagLetters() {
		if set.has(f.flag) {
			out = append(out, f.letter)
		}
	}
	return string(out)
}

func flagOf(c rune) (Flag, bool) {
	for _, f := range flagLetters() {
		if f.letter == c {
			return f.flag, true
		}
	}
	return 0, false
}
