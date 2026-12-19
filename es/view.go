// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"github.com/tom96da/re7"
	"github.com/tom96da/re7/internal/emit"
	"github.com/tom96da/re7/internal/engine"
)

// View matches texts of one encoding, whose units are S. Positions, lastIndex among them, are in units, and a part of
// the text in a result is a subslice of it, cut at its end, unless it is empty.
type View[E engine.Unit, S byte | uint16] struct {
	r     *Regexp
	base  re7.View[E, S]
	Hooks Hooks[S]
}

type (
	Latin1View = View[engine.Latin1, byte]
	UTF16View  = View[uint16, uint16]
)

func (r *Regexp) Latin1() Latin1View { return Latin1View{r: r, base: r.re.Latin1()} }

func (r *Regexp) UTF16() UTF16View { return UTF16View{r: r, base: r.re.UTF16()} }

// listen sorts the hooks of the call that starts.
func (v View[E, S]) listen() emit.Listeners[S] {
	// Avoids a call for a View without hooks, which most are.
	if len(v.Hooks) == 0 {
		return emit.Listeners[S]{}
	}
	return emit.Listen(v.Hooks, v.r.re.Program())
}

// run is RegExpBuiltinExec, with lastIndex set as ECMAScript says.
func (v View[E, S]) run(listeners *emit.Listeners[S], dst []int, text []S) ([]int, bool) {
	r := v.r
	r.countRun(listeners.Checkpoint)
	counts := r.flags.has(Global) || r.flags.has(Sticky)
	last := r.lastIndex
	if !counts {
		last = 0
	}
	if r.flags.has(Unicode) || r.flags.has(UnicodeSets) {
		last = pairStart(text, last)
	}
	var found bool
	if last <= len(text) {
		units := engine.Units[E](text)
		if r.flags.has(Sticky) {
			dst, found = engine.AppendSubmatchIndexAt(dst, r.re.Program(), units, last, listeners.Checkpoint)
		} else {
			dst, found = engine.AppendSubmatchIndex(dst, r.re.Program(), units, last, listeners.Checkpoint)
		}
	}
	if found && listeners.Match != nil {
		listeners.Match(dst)
	}
	switch {
	case found && counts:
		r.lastIndex = dst[1]
	case !found && counts:
		r.lastIndex = 0
	}
	return dst, found
}

// loopCheckpointEvery is how many searches of a loop over matches go between two calls of the checkpoint.
const loopCheckpointEvery = 64

// countRun calls the checkpoint every loopCheckpointEvery runs, as a search of its own is checked by the engine, and a
// loop over matches makes many short ones.
func (r *Regexp) countRun(checkpoint func()) {
	if checkpoint != nil {
		r.runs++
		if r.runs%loopCheckpointEvery == 0 {
			checkpoint()
		}
	}
}

// pairStart is where the character that includes the unit at pos starts, which is before pos in the middle of a pair.
func pairStart[S byte | uint16](text []S, pos int) int {
	if pos > 0 && pos < len(text) {
		high, low := rune(text[pos-1]), rune(text[pos])
		if high >= 0xd800 && high < 0xdc00 && low >= 0xdc00 && low <= 0xdfff {
			return pos - 1
		}
	}
	return pos
}

// scan is run with the positions in the buffer of r, which stay until the next scan.
func (v View[E, S]) scan(listeners *emit.Listeners[S], text []S) ([]int, bool) {
	buf := v.r.scratch[:0]
	// A listener of matches may search with r, which would overwrite the buffer it reads.
	if listeners.Match != nil {
		buf = nil
	}
	caps, found := v.run(listeners, buf, text)
	v.r.scratch = caps
	return caps, found
}

// eachMatch gives yield the positions of each match, which stay only until the next match. With shared they are in
// the buffer of r.
func (v View[E, S]) eachMatch(listeners *emit.Listeners[S], shared bool, text []S, yield func(caps []int)) {
	var buf []int
	if shared {
		buf = v.r.scratch[:0]
	}
	if v.r.flags.has(Global) {
		v.r.lastIndex = 0
	}
	for {
		caps, found := v.run(listeners, buf, text)
		if shared {
			v.r.scratch = caps
		}
		buf = caps[:0]
		if !found {
			return
		}
		yield(caps)
		if !v.r.flags.has(Global) {
			return
		}
		if caps[0] == caps[1] {
			v.r.lastIndex = v.advance(text, v.r.lastIndex)
		}
	}
}

func (v View[E, S]) advance(text []S, pos int) int {
	return engine.Step(v.r.re.Program(), engine.Units[E](text), pos)
}
