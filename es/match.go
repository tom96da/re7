// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"iter"

	"github.com/tom96da/re7/internal/blocks"
	"github.com/tom96da/re7/internal/emit"
)

// MatchArray is RegExpMatchArray of TypeScript. For a global Regexp it holds all the matches, and Index is -1.
type MatchArray[S any] ExecArray[S]

// Match is what Symbol.match does: the first match, or all of them for a global r. It returns nil for none.
func (v View[E, S]) Match(text []S) *MatchArray[S] {
	listeners := v.listen()
	if !v.r.flags.has(Global) {
		// Avoids copying the result to the heap.
		caps, found := v.scan(&listeners, text)
		if !found {
			return nil
		}
		first := new(MatchArray[S])
		v.fillResult((*ExecArray[S])(first), caps, text)
		return first
	}
	v.r.lastIndex = 0
	items := blocks.NewItems[[]S]()
	var buf []int
	// Avoids a call for each match, as eachMatch makes.
	for {
		caps, found := v.run(&listeners, buf, text)
		if !found {
			break
		}
		buf = caps[:0]
		if listeners.Result != nil {
			listeners.Result(emit.Piece[S]{Kind: emit.PieceText, Start: caps[0], End: caps[1]})
		} else {
			items.Append(piece(text, caps[0], caps[1]))
		}
		if caps[0] == caps[1] {
			v.r.lastIndex = v.advance(text, v.r.lastIndex)
		}
	}
	if listeners.Result != nil {
		return nil
	}
	all := items.Result()
	if all == nil {
		return nil
	}
	return &MatchArray[S]{Items: all, Index: -1}
}

// MatchAll is what Symbol.matchAll does, on a copy of r so that its lastIndex stays.
// A Regexp that is not global gives only the first. The hooks of the View are called as the iterator goes on.
func (v View[E, S]) MatchAll(text []S) iter.Seq[*ExecArray[S]] {
	return func(yield func(*ExecArray[S]) bool) {
		clone := *v.r
		clone.scratch = nil
		matcher := v
		matcher.r = &clone
		listeners := emit.Listen(v.Hooks, clone.re.Program())
		for {
			caps, ok := matcher.scan(&listeners, text)
			if !ok {
				return
			}
			found := new(ExecArray[S])
			matcher.fillResult(found, caps, text)
			if !yield(found) {
				return
			}
			if !clone.flags.has(Global) {
				return
			}
			if len(found.Items[0]) == 0 {
				clone.lastIndex = matcher.advance(text, clone.lastIndex)
			}
		}
	}
}
