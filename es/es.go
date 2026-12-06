// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

// Package es is the ECMAScript dialect of re7.
package es

import (
	"fmt"
	"strings"

	"github.com/tom96da/re7"
	"github.com/tom96da/re7/internal/ast"
)

// Flag changes how a pattern matches.
type Flag uint8

const (
	IgnoreCase Flag = 1 << iota // The i flag.
	Multiline                   // The m flag.
	DotAll                      // The s flag.
)

const (
	I = IgnoreCase
	M = Multiline
	S = DotAll
)

type flagLetter struct {
	flag   Flag
	letter rune
}

// flagLetters is in ECMAScript's canonical order.
func flagLetters() []flagLetter {
	return []flagLetter{{IgnoreCase, 'i'}, {Multiline, 'm'}, {DotAll, 's'}}
}

// Regexp is a compiled ECMAScript regular expression.
type Regexp struct {
	*re7.Regexp

	flags Flag
}

// Pattern is an ECMAScript expression for re7.Compile.
func Pattern(expr string, flags ...Flag) re7.Pattern {
	set := union(flags)
	return ast.NewPattern(expr, func(expr string) (*ast.Regexp, error) { return parse(expr, set) })
}

// Compile is re7.Compile of a Pattern, with the result seen as ECMAScript.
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
	set, ok := re7.InfoOf[Flag](re)
	if !ok {
		return nil, false
	}
	return &Regexp{Regexp: re, flags: set}, true
}

// Flags returns the flags as ECMAScript writes them.
func (re *Regexp) Flags() string {
	var out []rune
	for _, f := range flagLetters() {
		if re.flags&f.flag != 0 {
			out = append(out, f.letter)
		}
	}
	return string(out)
}

func parse(expr string, set Flag) (*ast.Regexp, error) {
	p := &parser{src: expr, multiline: set&Multiline != 0, dotAll: set&DotAll != 0}
	root, err := p.alternation(0)
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.src) {
		return nil, p.fail("unmatched ')'")
	}
	return &ast.Regexp{Root: root, NumGroups: p.groups, IgnoreCase: set&IgnoreCase != 0, Info: set}, nil
}

// FlagError describes a flag string that ParseFlags rejects.
type FlagError struct {
	Flags string
	Msg   string
	Err   error // The cause; may be nil.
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
		case !ok && strings.ContainsRune("dguvy", c):
			return 0, &FlagError{Flags: flags, Msg: "flag " + string(c) + " is not supported yet", Err: re7.ErrUnsupported}
		case !ok:
			return 0, &FlagError{Flags: flags, Msg: "unknown flag " + string(c)}
		case set&flag != 0:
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
