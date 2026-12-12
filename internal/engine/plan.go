// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import "sync/atomic"

// Plan is what a search of a program that can be run as a DFA needs beyond its instructions.
type Plan struct {
	Later Later
	// Pivot tells that a search looks for a literal that every match has after a part with no bound.
	Pivot    bool
	backward atomic.Pointer[Code]
	found    atomic.Pointer[finder]
}
