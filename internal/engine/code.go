// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

// Package engine runs a compiled program over text.
package engine

import (
	"cmp"
	"slices"
	"sync"
	"sync/atomic"
	"unicode"

	"github.com/tom96da/re7/internal/ast"
)

// SlotsPerGroup is the number of positions of a group, its start and its end.
const SlotsPerGroup = 2

// Unremembered is the Arg2 of a branch whose failures are not remembered.
const Unremembered = -1

// Monotone is the Arg2 of a branch whose failure at a count of the innermost counted loop around it holds at every
// larger count.
const Monotone = 1

// PerCount is the Arg2 of a branch in a counted loop whose failure holds only at the counts that it had.
const PerCount = 2

// Leftward is the Out of an OpLoop whose body is read leftward.
const Leftward = -1

// BackInsts is the length of OpBack with the instruction it applies to.
const BackInsts = 2

type Op uint8

const (
	OpRune      Op = iota // Consume Rune.
	OpRuneFold            // Consume a code point that folds to Rune.
	OpAny                 // Consume any code point.
	OpClass               // Consume a code point in Sets[Arg].
	OpSplit               // Try Out first, then Alt. Its failures take the rows of the table from Arg on.
	OpSplitMemo           // The same, and skip it where it has failed before. Arg2 is its OpRecord in a counted loop.
	OpMark                // Remember a failure at the bit of the table that the position stands for, and fail.
	// OpRecord remembers a failure of the branch at Arg, which is in a counted loop, and fails. Arg2 is Monotone or
	// PerCount, Out is where the OpLoopHead of the innermost counted loop around the branch is, and the Alt
	// instructions that follow are the OpLevel of each counted loop whose count the row depends on.
	OpRecord
	// OpLevel holds for an OpRecord or an OpMarkKeyed the register Arg of a count, and in Arg2 how many rows one of
	// the count is. It is not run.
	OpLevel
	OpStop        // End a run of a part of the program, which has failed.
	OpJmp         // Continue at Out.
	OpSave        // Store the position in capture slot Arg.
	OpAssert      // Check the assertion Assert, with the line terminators in Sets[Arg].
	OpResetCaps   // Clear capture slots Arg up to Arg2.
	OpLoopMark    // Store the position in register Arg.
	OpLoopCheck   // Fail when the position equals register Arg.
	OpMatch       // Report a match.
	OpBackref     // Consume what group Arg holds, or one that shares its name if Arg2 is set.
	OpBackrefFold // The same, ignoring case.
	OpLook        // Start a body that must match, using registers Arg and Arg+1.
	OpLookEnd     // Go back to where the body of register Arg started.
	OpNot         // Start a body that must not match, using register Arg, and continue at Out if it fails.
	OpNotEnd      // Fail, as the body of register Arg matched.
	OpBack        // Match the next instruction against what ends at the position, and skip it.
	OpNeed        // Fail unless at least Arg code units follow the position.
	OpSplitKeyed  // As OpSplitMemo, for a failure that the OpMarkKeyed at Arg2 remembers with what groups hold.
	// OpMarkKeyed remembers a failure of the branch at Arg, keyed by the capture slots in Arg of the instructions from Out
	// up to Alt, and fails. The Arg2 instructions from Alt on are the OpLevel of each counted loop around the branch.
	OpMarkKeyed
	// OpCount takes Arg to Arg2 characters, or any number from Arg if Arg2 is below zero, that the next instruction
	// takes, the most first if OpFewer follows it and the fewest first if OpMore does, with register Out, and skips the
	// three.
	OpCount
	OpFewer // Give back the last character that the OpCount two before took.
	OpMore  // Take one more character for the OpCount two before.
	// OpLoop starts the count in register Arg of a loop that is to make at least Arg2 iterations. Out is the fewest
	// units that a match has after the loop, or Leftward. Alt is set if what follows the loop and what an iteration can
	// take depend on the position alone, and the body has no loop.
	OpLoop
	// OpLoopHead enters the body at Out below the least count of the OpLoop before, leaves at Alt from Arg2 on, and in
	// between goes on to the branch that follows, which chooses between the two. It fails where fewer units are left
	// than the Out of the OpLoop before.
	OpLoopHead
	// OpLoopNext counts an iteration in register Arg and continues at Out. What it does with an iteration that began at
	// register Arg+1 and matched nothing is in the flags of Arg2.
	OpLoopNext
	// OpLoopViable is an OpLoop, and OpLoopNextViable an OpLoopNext, of a loop that can find the counts from which the
	// rest of the pattern can match at each position. They fail where the count is not one of those.
	OpLoopViable
	OpLoopNextViable
)

// The flags of an OpLoopNext.
const (
	EmptyFails = 1 << iota // Past the least count, an iteration that matched nothing fails.
	EmptySkips             // Below the least count, an iteration that matched nothing makes up the least count.
	EmptyLeaps             // The same, but only up to the counts that the text left cannot tell apart.
)

// CountInsts is the length of OpCount with the instructions it reads.
const CountInsts = 3

// Inst is one instruction. Instructions that do not jump continue at the next one.
type Inst struct {
	Op        Op
	Assert    ast.Assertion
	Out, Alt  int
	Arg, Arg2 int
	Rune      rune
	// Where the innermost iteration around the instruction begins, at an OpLoopMark or the OpLoopHead of a counted
	// loop, or 0. It is narrow so that it shares a word with Rune, which keeps the instruction from growing.
	Within int32
}

type Set struct {
	Ranges []ast.Range
	Negate bool
	Fold   bool // Also match a code point whose case variant is in Ranges.
	// Once Prepare has run, Ranges are in order and the bits tell for each character below lowLimit whether the set
	// holds it, with Negate and Fold applied.
	low [lowLimit / wordBits]uint64
}

// lowLimit is where the characters end that a set tells by a bit.
const lowLimit = 256

// fewRanges is how many ranges a set reads one by one, which is quicker than halving them.
const fewRanges = 8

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
	Names           *GroupNames // Nil if no group is named.
	Canonicalize    func(rune) rune
	NumRegs         int32
	Rows            int32 // Rows of bits in the table of failures, of the branches that are not Monotone.
	PlainRows       int32 // How many of those rows come first, which are of the branches outside every counted loop.
	Least           int32 // Rows of least counts in the table of failures, of the Monotone branches.
	CodeUnits       bool
	EmptyAfterMatch bool
	Whole           bool   // The pattern is the prefix and nothing else.
	Literal         bool   // As Whole, but the pattern may have groups.
	Prefix          string // What every match starts with, as UTF-8.
	Required        string // What every match contains, as UTF-8, if Prefix is empty.
	// First is which of the units below 256 a match can start with, if Jumps is set.
	First [4]uint64
	// Jumps tells that a search can jump over the units that First leaves out.
	Jumps       bool
	Anchored    bool // A match can start only at the beginning of the text.
	EndAnchored bool // A match can end only at the end of the text.
	// EndsWithLiteral tells that a match can end only at the end of the text, and that it ends with the prefix or,
	// where there is none, the required text.
	EndsWithLiteral bool
	// EndLiteralOnly tells that a match can end only at the end of the text, and that it is the prefix or, where there
	// is none, the required text, with nothing else but assertions.
	EndLiteralOnly bool
	// Folded tells that every match starts with at least two characters, and that some of them have others that can
	// stand for them, which Plan.Later gives the places of.
	Folded bool
	// Detached is set on the part before a Pivot, where no string of it has, side by side, a character that can end it
	// and the first character of the literal after it.
	Detached bool
	// VisitOnce has a search that remembers failures take a branch only once at a position. That is the rule of Go's
	// regexp, which the loop registers stand in for.
	VisitOnce bool
	Find      Find
	crowding  atomic.Uint32 // Whether the program is crowded, or unasked.
	MinLength int           // The fewest characters that a match has, each of which takes a unit at least.
	Plan      *Plan         // Nil if no search of the program needs one.
	Splits    int           // How many OpSplit instructions there are, which the backtracks of one run grow with.
	// How many branches the pattern has as it was written, with those of a repetition written out counted once. The
	// allowances of backtracks grow with it.
	Branches int
	// Terminators is the index in Sets of the line terminators, or -1. It is narrow so that it shares a word with the
	// flags that follow, which keeps the struct in its allocation size.
	Terminators int32
	Counted     bool // The backtracks are counted, as the program can run for long.
	Memoizable  bool // False when a back reference reads captures that the table cannot key a failure by.
	Keyed       bool // A failure is remembered with the capture slots that back references read.
	DFA         bool // The program can be run as a DFA.
	// The prefix or, where there is none, the required text, in each encoding.
	encoded  atomic.Pointer[encodings]
	memoized atomic.Pointer[Code] // The same with OpSplitMemo, made when a search first remembers failures.
}

// Later finds out from the pattern what a search needs only once it needs it, as finding out at each compile would
// slow down compiling a pattern that is never searched that way.
type Later interface {
	// Reverse returns the program read from right to left, for a DFA that finds where a match starts, or nil.
	Reverse() *Code
	// Crowded tells whether one run can backtrack in proportion to the square of the text.
	Crowded() bool
	// Pivot returns the literal of the Pivot with the part before it compiled from right to left, or a nil part if
	// there is no such literal or the part cannot be compiled.
	Pivot() (string, *Code)
	// Literals returns what every match starts with, or nil if a search cannot look for that.
	Literals() *Literals
	// Folded returns, for each of the characters that every match starts with, the characters that can stand there, or
	// nil if a search cannot look for them. It also tells whether a match is those characters and nothing else, with no
	// group.
	Folded() ([][]rune, bool)
}

func (s *Set) Contains(r rune) bool {
	// Avoids going through the ranges for a character below lowLimit, as most characters of most text are.
	if 0 <= r && r < lowLimit {
		return s.low[r/wordBits]&(1<<(r%wordBits)) != 0
	}
	return s.slow(r)
}

// Prepare puts the ranges in order and fills the bits of the characters below lowLimit.
func (s *Set) Prepare() {
	// Avoids sorting ranges that are in order, as a parsed class has them.
	if !ordered(s.Ranges) {
		s.Ranges = sorted(s.Ranges)
	}
	s.low = [lowLimit / wordBits]uint64{}
	// Avoids a test for each low character, as the ranges tell the bits.
	for _, rg := range s.Ranges {
		// Avoids the ranges beyond the low characters, which come after them in order.
		if rg.Lo >= lowLimit {
			break
		}
		for r := max(rg.Lo, 0); r <= min(rg.Hi, lowLimit-1); r++ {
			s.low[r/wordBits] |= 1 << (r % wordBits)
		}
	}
	if s.Fold {
		s.foldLow()
	}
	if s.Negate {
		for i := range s.low {
			s.low[i] = ^s.low[i]
		}
	}
}

// ordered tells whether each range comes after the one before it.
func ordered(ranges []ast.Range) bool {
	for i := 1; i < len(ranges); i++ {
		if ranges[i].Lo <= ranges[i-1].Hi {
			return false
		}
	}
	return true
}

// sorted returns the ranges in order and joined where they meet.
func sorted(ranges []ast.Range) []ast.Range {
	ranges = slices.Clone(ranges)
	slices.SortFunc(ranges, func(a, b ast.Range) int { return cmp.Compare(a.Lo, b.Lo) })
	merged := ranges[:0]
	for _, rg := range ranges {
		if n := len(merged); n > 0 && rg.Lo <= merged[n-1].Hi+1 {
			merged[n-1].Hi = max(merged[n-1].Hi, rg.Hi)
			continue
		}
		merged = append(merged, rg)
	}
	return merged
}

// Prepare prepares the sets of the program, which is done once the program is made.
func (p *Code) Prepare() {
	for i := range p.Sets {
		p.Sets[i].Prepare()
	}
}

// foldLow adds the low characters whose case variants the set holds.
func (s *Set) foldLow() {
	folds := lowFolds()
	held := s.low
	for r := range rune(lowLimit) {
		if held[r/wordBits]&(1<<(r%wordBits)) != 0 {
			for i, word := range folds.low[r] {
				s.low[i] |= word
			}
		}
	}
	// A character beyond lowLimit can be the case variant of a low one.
	for _, pair := range folds.high {
		if s.has(pair.high) {
			s.low[pair.low/wordBits] |= 1 << (pair.low % wordBits)
		}
	}
}

// foldTable holds, for each low character, the bits of its low case variants, and the pairs of a low character with
// a case variant beyond lowLimit, which are few.
type foldTable struct {
	low  [lowLimit][lowLimit / wordBits]uint64
	high []variant
}

type variant struct{ low, high rune }

// lowFolds returns the table, which is made once for all the sets.
//
//nolint:gochecknoglobals // made once for all the sets
var lowFolds = sync.OnceValue(func() *foldTable {
	table := &foldTable{}
	for r := range rune(lowLimit) {
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			if f < lowLimit {
				table.low[r][f/wordBits] |= 1 << (f % wordBits)
			} else {
				table.high = append(table.high, variant{low: r, high: f})
			}
		}
	}
	return table
})

func (s *Set) slow(r rune) bool {
	in := s.has(r)
	if !in && s.Fold {
		for f := unicode.SimpleFold(r); f != r && !in; f = unicode.SimpleFold(f) {
			in = s.has(f)
		}
	}
	return in != s.Negate
}

func (s *Set) has(r rune) bool {
	ranges := s.Ranges
	// Avoids reading each range of a large set, such as a category, as the ranges are in order.
	for len(ranges) > fewRanges {
		half := len(ranges) >> 1
		switch {
		case r < ranges[half].Lo:
			ranges = ranges[:half]
		case r > ranges[half].Hi:
			ranges = ranges[half+1:]
		default:
			return true
		}
	}
	for _, rg := range ranges {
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
