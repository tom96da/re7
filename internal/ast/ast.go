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
)

type Assertion uint8

const (
	AssertBeginText Assertion = iota
	AssertEndText
	AssertBeginLine
	AssertEndLine
	AssertWordBoundary
	AssertNotWordBoundary
)

type Range struct {
	Lo, Hi rune
}

type Node struct {
	Kind   Kind
	Rune   rune
	Ranges []Range // For a line assertion, the line terminators.
	Negate bool
	Fold   bool // Ignore case.
	Assert Assertion
	Subs   []*Node
	Lo, Hi int // Hi below zero means unbounded.
	Lazy   bool
	Index  int
}

type Tree struct {
	// ResetCaptures clears the groups inside a repetition at the start of each iteration.
	ResetCaptures         bool
	RejectEmptyIterations bool // Applies only past the minimum count.

	Root      *Node
	NumGroups int // Does not count group 0.
}
