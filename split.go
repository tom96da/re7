// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package re7

import (
	"github.com/tom96da/re7/internal/blocks"
	"github.com/tom96da/re7/internal/emit"
	"github.com/tom96da/re7/internal/engine"
	"github.com/tom96da/re7/internal/parse"
)

// Split cuts s as the dialect of the pattern does. A negative n means no limit, and 0 gives nil.
func (v View[E, S]) Split(s []S, n int) [][]S {
	if n == 0 {
		return nil
	}
	listeners := v.listen()
	if result := listeners.Result; result != nil {
		v.eachItem(&listeners, s, n, func(start, end int) { emit.Item(result, start, end) })
		return nil
	}
	items := blocks.NewItems[[]S]()
	v.eachItem(&listeners, s, n, func(start, end int) {
		switch {
		case start < 0:
			items.Append(nil)
		case start == end:
			// An item that is empty is not nil, which stands for a group that has no text.
			items.Append([]S{})
		default:
			items.Append(s[start:end:end])
		}
	})
	if out := items.Result(); out != nil {
		return out
	}
	return [][]S{}
}

func (v View[E, S]) eachItem(listeners *emit.Listeners[S], s []S, n int, each func(start, end int)) {
	spec, _ := parse.SpecOf(v.re.source)
	if spec.Split == nil {
		each(0, len(s))
		return
	}
	units := engine.Units[E](s)
	// Keeps the hooks of the View out of the closure, which goes to the heap.
	program := v.re.program
	search, done := engine.Searcher(program, units, listeners.Checkpoint)
	defer done()
	search = listeners.ObserveSearch(search)
	step := func(pos int) int { return engine.Step(program, units, pos) }
	spec.Split(parse.NewSplitter(len(s), n, v.re.source.String() == "", search, step, each))
}

// Split cuts s as the dialect of the pattern does. A negative n means no limit, and 0 gives nil.
func (re *Regexp) Split(s string, n int) []string {
	if n == 0 {
		return nil
	}
	items := blocks.NewItems[string]()
	re.utf8().eachItem(&emit.Listeners[byte]{}, engine.Bytes(s), n, func(start, end int) {
		if start < 0 {
			items.Append("")
			return
		}
		items.Append(s[start:end])
	})
	if out := items.Result(); out != nil {
		return out
	}
	return []string{}
}
