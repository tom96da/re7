// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package re7

import (
	"github.com/tom96da/re7/internal/blocks"
	"github.com/tom96da/re7/internal/engine"
)

// View searches text of the encoding that E tells. S is the type of a unit that the caller holds, and
// positions are in units.
type View[E engine.Unit, S byte | uint16] struct {
	re *Regexp
}

type (
	Latin1View = View[engine.Latin1, byte]
	UTF16View  = View[uint16, uint16]
)

func (re *Regexp) Latin1() Latin1View { return Latin1View{re} }

func (re *Regexp) UTF16() UTF16View { return UTF16View{re} }

//nolint:revive,nolintlint // revive reports this or the function Match, whose names are those of Go's regexp
func (v View[E, S]) Match(s []S) bool { return engine.Match(&v.re.program, engine.Units[E](s)) }

func (v View[E, S]) Find(s []S) []S { return part(s, v.FindIndex(s)) }

func (v View[E, S]) FindIndex(s []S) []int { return engine.Index(&v.re.program, engine.Units[E](s), 0) }

func (v View[E, S]) FindSubmatch(s []S) [][]S { return parts(s, v.FindSubmatchIndex(s)) }

func (v View[E, S]) FindSubmatchIndex(s []S) []int {
	return engine.SubmatchIndex(&v.re.program, engine.Units[E](s), 0)
}

func (v View[E, S]) FindAll(s []S, n int) [][]S {
	out := blocks.NewItems[[]S]()
	engine.All(&v.re.program, engine.Units[E](s), n, func(caps []int) { out.Append(part(s, caps)) })
	return out.Result()
}

func (v View[E, S]) FindAllIndex(s []S, n int) [][]int {
	out := blocks.NewItems[[]int]()
	var block []int
	engine.All(&v.re.program, engine.Units[E](s), n, func(caps []int) { out.Append(keep(&block, caps[:2])) })
	return out.Result()
}

func (v View[E, S]) FindAllSubmatch(s []S, n int) [][][]S {
	out := blocks.NewItems[[][]S]()
	engine.All(&v.re.program, engine.Units[E](s), n, func(caps []int) { out.Append(parts(s, caps)) })
	return out.Result()
}

func (v View[E, S]) FindAllSubmatchIndex(s []S, n int) [][]int {
	out := blocks.NewItems[[]int]()
	var block []int
	engine.All(&v.re.program, engine.Units[E](s), n, func(caps []int) { out.Append(keep(&block, caps)) })
	return out.Result()
}
