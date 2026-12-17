// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package re7

import (
	"github.com/tom96da/re7/internal/blocks"
	"github.com/tom96da/re7/internal/engine"
	"github.com/tom96da/re7/internal/parse"
)

// Split cuts s as the dialect of the pattern does. A negative n means no limit, and 0 gives nil.
func (v View[E, S]) Split(s []S, n int) [][]S {
	if n == 0 {
		return nil
	}
	parts := blocks.Builder[[]S]{Limit: blocks.ItemsPerBlock}
	v.divide(s, n, func(start, end int) {
		switch {
		case start < 0:
			parts.Put(append(parts.Dst(), nil))
		case start == end:
			// A part that is empty is not nil, which stands for a group that has no text.
			parts.Put(append(parts.Dst(), []S{}))
		default:
			parts.Put(append(parts.Dst(), s[start:end:end]))
		}
	})
	if out := parts.Result(); out != nil {
		return out
	}
	return [][]S{}
}

func (v View[E, S]) divide(s []S, n int, emit func(from, to int)) {
	spec, _ := parse.SpecOf(v.re.source)
	if spec.Split == nil {
		emit(0, len(s))
		return
	}
	units := engine.Units[E](s)
	search, done := engine.Searcher(&v.re.program, units)
	defer done()
	step := func(pos int) int { return engine.Step(&v.re.program, units, pos) }
	spec.Split(parse.NewSplitter(len(s), n, v.re.source.String() == "", search, step, emit))
}

// Split cuts s as the dialect of the pattern does. A negative n means no limit, and 0 gives nil.
func (re *Regexp) Split(s string, n int) []string {
	if n == 0 {
		return nil
	}
	out := []string{}
	re.utf8().divide(engine.Bytes(s), n, func(from, to int) {
		if from < 0 {
			out = append(out, "")
			return
		}
		out = append(out, s[from:to])
	})
	return out
}
