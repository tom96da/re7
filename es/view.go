// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"github.com/tom96da/re7"
	"github.com/tom96da/re7/internal/engine"
)

// View adds the searches from an offset that ECMAScript needs.
type View[E engine.Unit, S byte | uint16] struct {
	re7.View[E, S]

	program *engine.Program
}

type (
	Latin1View = View[engine.Latin1, byte]
	UTF16View  = View[uint16, uint16]
)

func (re *Regexp) Latin1() Latin1View { return Latin1View{re.Regexp.Latin1(), re.Program()} }

func (re *Regexp) UTF16() UTF16View { return UTF16View{re.Regexp.UTF16(), re.Program()} }

// FindSubmatchIndexFrom is limited to matches at offset from or later, but ^ and \b see all of s.
func (v View[E, S]) FindSubmatchIndexFrom(s []S, from int) []int {
	return engine.SubmatchIndex(v.program, engine.Units[E](s), from)
}

func (v View[E, S]) AppendSubmatchIndex(dst []int, s []S, from int) ([]int, bool) {
	return engine.AppendSubmatchIndex(dst, v.program, engine.Units[E](s), from)
}
