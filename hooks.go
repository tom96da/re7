// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package re7

import "github.com/tom96da/re7/internal/emit"

// Hooks lets a caller listen to what a call of a View does, in any dialect. The listeners are read once when a call
// starts and run on the goroutine of the call, those of one event in the order given. A listener that panics stops the
// call, which holds nothing of the Regexp, and the Regexp is usable afterwards.
type Hooks[S byte | uint16] = []Hook[S]

// Hook is a listener with the event it is for, made by OnCheckpoint, OnMatch or OnResult. S is the unit of the View.
type Hook[S byte | uint16] = emit.Hook[S]

// listening is what OnCheckpoint and OnMatch return, which a Hook of any unit takes.
type listening = emit.Listening

// OnCheckpoint listens to the search as it goes on. The listener is called now and then, also in the loops over many
// matches, so that the time between two calls does not grow with the length of the text, except for the memory that a
// search grows in proportion to it.
func OnCheckpoint(listener func()) listening { return emit.OnCheckpoint(listener) }

// OnMatch listens to each match that a search of the call finds, in order, also one that the call does not use.
func OnMatch(listener func(m *Submatches)) listening { return emit.OnMatch(listener) }

// OnResult takes the result of the methods that find all, replace or split, which then return nil. The listener gets
// the result in pieces, in order. A list gives one piece for each item, NumSubexp() + 1 for each match of the methods
// that find submatches. A replacement gives its ranges joined where they touch, and the text before a match comes
// before the function that is called for it.
func OnResult[S byte | uint16](listener func(p Piece[S])) Hook[S] { return emit.OnResult(listener) }

type (
	// Submatches is where a match and its groups are, valid during the call of the listener only.
	Submatches = emit.Submatches
	// Piece is a piece of a result. Start and End are positions in the text or in the replacement, and Units, valid
	// until the listener returns, holds what a function made. A PieceMissing item is a group that took no part.
	Piece[S byte | uint16] = emit.Piece[S]
	// Kind tells what a piece is, and so where its units are.
	Kind = emit.Kind
)

const (
	PieceText        = emit.PieceText
	PieceReplacement = emit.PieceReplacement
	PieceFunction    = emit.PieceFunction
	PieceMissing     = emit.PieceMissing
)
