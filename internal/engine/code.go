// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

// Package engine runs a compiled program over text.
package engine

import (
	"sync/atomic"
	"unicode"

	"github.com/tom96da/re7/internal/ast"
)

// SlotsPerGroup is the number of positions of a group, its start and its end.
const SlotsPerGroup = 2

// Unremembered is the Arg2 of a branch whose failures are not remembered.
const Unremembered = -1

// BackInsts is the length of OpBack with the instruction it applies to.
const BackInsts = 2

type Op uint8

const (
	OpRune        Op = iota // Consume Rune.
	OpRuneFold              // Consume a code point that folds to Rune.
	OpAny                   // Consume any code point.
	OpClass                 // Consume a code point in Sets[Arg].
	OpSplit                 // Try Out first, then Alt.
	OpSplitMemo             // The same, and skip it where it has failed before.
	OpMark                  // Remember that the branch Arg has failed at the position, and fail.
	OpJmp                   // Continue at Out.
	OpSave                  // Store the position in capture slot Arg.
	OpAssert                // Check the assertion Assert, with the line terminators in Sets[Arg].
	OpResetCaps             // Clear capture slots Arg up to Arg2.
	OpLoopMark              // Store the position in register Arg.
	OpLoopCheck             // Fail when the position equals register Arg.
	OpMatch                 // Report a match.
	OpBackref               // Consume what group Arg holds, or one that shares its name if Arg2 is set.
	OpBackrefFold           // The same, ignoring case.
	OpLook                  // Start a body that must match, using registers Arg and Arg+1.
	OpLookEnd               // Go back to where the body of register Arg started.
	OpNot                   // Start a body that must not match, using register Arg, and continue at Out if it fails.
	OpNotEnd                // Fail, as the body of register Arg matched.
	OpBack                  // Match the next instruction against what ends at the position, and skip it.
)

// Inst is one instruction. Instructions that do not jump continue at the next one.
type Inst struct {
	Op        Op
	Assert    ast.Assertion
	Out, Alt  int
	Arg, Arg2 int
	Rune      rune
}

type Set struct {
	Ranges []ast.Range
	Negate bool
	Fold   bool // Also match a code point whose case variant is in Ranges.
}

// MaxInners is how many alternatives a search looks for the literals of.
const MaxInners = 8

// AnyRun is the Run of an Inner whose characters before the literal can be any.
const AnyRun = -1

// Inner is a literal that every match has, with how many characters come before it in the match.
// A search looks for the literal and tries the starts that are near enough.
type Inner struct {
	Literal  string
	Min, Max int // Characters before the literal, and -1 if there is no bound.
	Run      int // With no bound, the set that the last of those characters are in, or AnyRun.
	Before   int // With no bound, how many characters can come before those of Run.
	encoded  atomic.Pointer[encodings]
}

// Code is what the compiler makes of a pattern and the machine runs.
// It holds a pointer to the names and a narrow count of registers to stay in its allocation size.
type Code struct {
	Insts           []Inst
	Sets            []Set
	NumGroups       int
	Names           *[]string // Nil if no group is named.
	Canonicalize    func(rune) rune
	NumRegs         int32
	CodeUnits       bool
	EmptyAfterMatch bool
	Whole           bool   // The pattern is the prefix and nothing else.
	Prefix          string // What every match starts with, as UTF-8.
	Required        string // What every match contains, as UTF-8, if Prefix is empty.
	// First is which of the units below 256 a match can start with, if Jumps is set.
	First [4]uint64
	// Jumps tells that a search can jump over the units that First leaves out.
	Jumps      bool
	Anchored   bool     // A match can start only at the beginning of the text.
	Inners     []*Inner // One for each alternative of the pattern, or one for all of it.
	Splits     int      // How many branches there are, each numbered in Arg.
	Counted    bool     // The backtracks are counted, as the program can run for long.
	Memoizable bool     // False when a back reference reads the captures.
	// DFA tells that the program can be run as a DFA, which needs Reverse, the program read from right to left.
	DFA         bool
	Reverse     func() *Code
	Terminators int // Index in Sets of the line terminators, or -1.
	encoded     atomic.Pointer[encodings]
	requiredIn  atomic.Pointer[encodings]
	memoized    atomic.Pointer[Code] // The same with OpSplitMemo, made when a search first remembers failures.
	backward    atomic.Pointer[Code]
}

func (s *Set) Contains(r rune) bool {
	in := s.has(r)
	if !in && s.Fold {
		for f := unicode.SimpleFold(r); f != r && !in; f = unicode.SimpleFold(f) {
			in = s.has(f)
		}
	}
	return in != s.Negate
}

func (s *Set) has(r rune) bool {
	for _, rg := range s.Ranges {
		if rg.Lo <= r && r <= rg.Hi {
			return true
		}
	}
	return false
}

func foldEqual(a, b rune) bool {
	if a == b {
		return true
	}
	for f := unicode.SimpleFold(a); f != a; f = unicode.SimpleFold(f) {
		if f == b {
			return true
		}
	}
	return false
}
