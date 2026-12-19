// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import "sync/atomic"

// Find is how a search looks for where a match starts.
type Find uint8

// The zero value is a search that goes through the positions, or the units that First allows.
const (
	FindScan Find = iota
	FindAnchored
	FindEndAnchored
	FindPrefix
	FindInner
	FindLiterals
	FindFolded
	FindPivot
)

// Plan is what a search needs beyond the instructions of a program.
type Plan struct {
	Later  Later   // Nil if the program cannot be run as a DFA and does not look for Literals.
	Inners []Inner // One for each alternative of the pattern, or one for all of it.

	backward atomic.Pointer[Code]
	found    atomic.Pointer[finder]
	places   atomic.Pointer[Folded]
	onePass  atomic.Pointer[onePass]
}

// reversed returns the program read from right to left once made, or nil if it cannot be.
func (p *Code) reversed() *Code {
	if known := p.Plan.backward.Load(); known != nil {
		return known
	}
	made := p.Plan.Later.Reverse()
	if made == nil {
		return nil
	}
	p.Plan.backward.CompareAndSwap(nil, made)
	return p.Plan.backward.Load()
}

// dfaAfter is how many starts a search tries before it gives the rest to the DFAs.
const dfaAfter = 8

// What crowding holds.
const (
	unasked uint32 = iota
	crowded
	spacious
)

// isCrowded asks once whether p is crowded.
func (p *Code) isCrowded() bool {
	switch p.crowding.Load() {
	case crowded:
		return true
	case spacious:
		return false
	}
	found := p.DFA && p.Plan.Later.Crowded()
	state := spacious
	if found {
		state = crowded
	}
	p.crowding.Store(state)
	return found
}
