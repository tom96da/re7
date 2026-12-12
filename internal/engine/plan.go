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
	FindPrefix
	FindInner
	FindPivot
)

// Plan is what a search needs beyond the instructions of a program.
type Plan struct {
	Later  Later   // Nil if the program cannot be run as a DFA.
	Inners []Inner // One for each alternative of the pattern, or one for all of it.

	backward atomic.Pointer[Code]
	found    atomic.Pointer[finder]
}
