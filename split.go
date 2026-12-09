// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package re7

import (
	"github.com/tom96da/re7/internal/engine"
	"github.com/tom96da/re7/internal/parse"
)

// Split cuts s as the dialect of the pattern does. A negative n means no limit, and 0 gives nil.
func (v View[E, S]) Split(s []S, n int) [][]S {
	if n == 0 {
		return nil
	}
	out := [][]S{}
	v.divide(s, n, func(start, end int) {
		if start < 0 {
			out = append(out, nil)
			return
		}
		if start == end {
			// A part that is empty is not nil, which stands for a group that has no text.
			out = append(out, []S{})
			return
		}
		out = append(out, s[start:end:end])
	})
	return out
}

func (v View[E, S]) divide(s []S, n int, emit func(from, to int)) {
	spec, _ := parse.SpecOf(v.re.source)
	if spec.Split == nil {
		emit(0, len(s))
		return
	}
	units := engine.Units[E](s)
	var found []int
	search := func(from int) []int {
		var ok bool
		if found, ok = engine.AppendSubmatchIndex(found[:0], &v.re.program, units, from); !ok {
			return nil
		}
		return found
	}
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
