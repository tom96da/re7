// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

// Package ast is the syntax tree that every dialect's parser produces and the engine compiles.
package ast

type Kind uint8

const (
	KindEmpty Kind = iota
	KindRune
	KindAny
	KindClass
	KindAssert
	KindConcat
	KindAlt
	KindRepeat
	KindGroup
	KindBackref // Match again what group Index holds.
	KindLook    // Look around for Subs[0], or for its absence with Negate.
)

type Assertion uint8

const (
	AssertBeginText Assertion = iota
	AssertEndText
	AssertBeginLine
	AssertEndLine
	AssertWordBoundary
	AssertNotWordBoundary
	AssertFoldedWordBoundary    // The compiler chooses it by the rules, and no parser writes it.
	AssertNotFoldedWordBoundary // As above.
)

type Range struct {
	Lo, Hi rune
}

type Node struct {
	Kind   Kind
	Rune   rune
	Ranges []Range
	Negate bool
	Fold   bool // Ignore case.
	// Other groups share the name of group Index, and the one that holds something is meant.
	// The field is here to fit in the padding.
	Duplicated bool
	Behind     bool // The look is for what ends at the position.
	Assert     Assertion
	Subs       []*Node
	Lo, Hi     int // Hi below zero means unbounded.
	Lazy       bool
	Index      int
}

// Rules is how a tree matches. The zero value is the behavior of Go's regexp.
type Rules struct {
	// CodeUnits makes a character of the pattern and of the text a code unit of UTF-16.
	CodeUnits bool
	// ResetCaptures clears the groups inside a repetition at the start of each iteration.
	ResetCaptures         bool
	RejectEmptyIterations bool // Applies only past the minimum count.
	// EmptyAfterMatch counts, among successive matches, an empty one where another match ends.
	EmptyAfterMatch bool
	LineTerminators []Range // Empty means the newline alone.
	// FoldedWordBoundary counts as a word character, where case is ignored, what has a case variant that is one.
	FoldedWordBoundary bool
	// Nil means simple case folding, and what it maps together are simple case variants.
	Canonicalize func(r rune) rune
	// Keeps a pattern that does not ignore case from finding them.
	Irregular func() *Irregular
}

// Irregular is the characters that a class cannot be closed over a range at a time for.
type Irregular struct {
	Apart  []Range  // All of them, in order.
	Linked []Linked // Those that match other characters.
}

// Linked is a character with the others that it matches.
type Linked struct {
	Rune     rune
	Variants []rune
}

type Tree struct {
	Root      *Node
	NumGroups int // Does not count group 0.
	// By group number with "" for a group without a name, or nil if no group has one.
	Names []string
}
