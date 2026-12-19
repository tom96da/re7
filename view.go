// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package re7

import (
	"github.com/tom96da/re7/internal/blocks"
	"github.com/tom96da/re7/internal/emit"
	"github.com/tom96da/re7/internal/engine"
)

// View matches texts of one encoding, whose units are S. Positions are in units.
type View[E engine.Unit, S byte | uint16] struct {
	re    *Regexp
	Hooks Hooks[S]
}

type (
	Latin1View = View[engine.Latin1, byte]
	UTF16View  = View[uint16, uint16]
)

func (re *Regexp) Latin1() Latin1View { return Latin1View{re: re} }

func (re *Regexp) UTF16() UTF16View { return UTF16View{re: re} }

// listen sorts the hooks of the call that starts.
func (v View[E, S]) listen() emit.Listeners[S] {
	// Avoids a call for a View without hooks, which most are.
	if len(v.Hooks) == 0 {
		return emit.Listeners[S]{}
	}
	return emit.Listen(v.Hooks, v.re.program)
}

//nolint:revive,nolintlint // revive reports this or the function Match, whose names are those of Go's regexp
func (v View[E, S]) Match(s []S) bool {
	listeners := v.listen()
	if listeners.Match == nil {
		return engine.Match(v.re.program, engine.Units[E](s), listeners.Checkpoint)
	}
	return v.firstMatch(&listeners, s, false) != nil
}

// firstMatch finds the first match, with its groups if groups is set or a listener of matches wants them, and gives it
// to that listener.
func (v View[E, S]) firstMatch(listeners *emit.Listeners[S], s []S, groups bool) []int {
	var caps []int
	if groups || listeners.Match != nil {
		caps = engine.SubmatchIndex(v.re.program, engine.Units[E](s), 0, listeners.Checkpoint)
	} else {
		caps = engine.Index(v.re.program, engine.Units[E](s), 0, listeners.Checkpoint)
	}
	if caps != nil && listeners.Match != nil {
		listeners.Match(caps)
	}
	return caps
}

func (v View[E, S]) Find(s []S) []S { return matched(s, v.FindIndex(s)) }

func (v View[E, S]) FindIndex(s []S) []int {
	listeners := v.listen()
	if caps := v.firstMatch(&listeners, s, false); caps != nil {
		return caps[:engine.SlotsPerGroup:engine.SlotsPerGroup]
	}
	return nil
}

func (v View[E, S]) FindSubmatch(s []S) [][]S { return submatches(s, v.FindSubmatchIndex(s)) }

func (v View[E, S]) FindSubmatchIndex(s []S) []int {
	listeners := v.listen()
	return v.firstMatch(&listeners, s, true)
}

func (v View[E, S]) FindAll(s []S, n int) [][]S {
	listeners := v.listen()
	if listeners.Result != nil {
		v.giveMatches(&listeners, s, n, false)
		return nil
	}
	out := blocks.NewItems[[]S]()
	// Avoids a second call for each match, which a helper shared by the methods that find all would add.
	each := func(caps []int) { out.Append(matched(s, caps)) }
	engine.All(v.re.program, engine.Units[E](s), n, listeners.Observe(each), listeners.Checkpoint)
	return out.Result()
}

// giveMatches gives the listener of the result each match, or with groups each match and its groups, as items.
func (v View[E, S]) giveMatches(listeners *emit.Listeners[S], s []S, n int, groups bool) {
	slots := engine.SlotsPerGroup
	if groups {
		slots *= v.re.NumSubexp() + 1
	}
	result := listeners.Result
	engine.All(v.re.program, engine.Units[E](s), n, listeners.Observe(func(caps []int) {
		for i := 0; i < slots; i += engine.SlotsPerGroup {
			emit.Item(result, caps[i], caps[i+1])
		}
	}), listeners.Checkpoint)
}

func (v View[E, S]) FindAllIndex(s []S, n int) [][]int {
	listeners := v.listen()
	if listeners.Result != nil {
		v.giveMatches(&listeners, s, n, false)
		return nil
	}
	out := blocks.NewItems[[]int]()
	var block []int
	each := func(caps []int) { out.Append(keep(&block, caps[:engine.SlotsPerGroup])) }
	engine.All(v.re.program, engine.Units[E](s), n, listeners.Observe(each), listeners.Checkpoint)
	return out.Result()
}

func (v View[E, S]) FindAllSubmatch(s []S, n int) [][][]S {
	listeners := v.listen()
	if listeners.Result != nil {
		v.giveMatches(&listeners, s, n, true)
		return nil
	}
	out := blocks.NewItems[[][]S]()
	each := func(caps []int) { out.Append(submatches(s, caps)) }
	engine.All(v.re.program, engine.Units[E](s), n, listeners.Observe(each), listeners.Checkpoint)
	return out.Result()
}

func (v View[E, S]) FindAllSubmatchIndex(s []S, n int) [][]int {
	listeners := v.listen()
	if listeners.Result != nil {
		v.giveMatches(&listeners, s, n, true)
		return nil
	}
	out := blocks.NewItems[[]int]()
	var block []int
	each := func(caps []int) { out.Append(keep(&block, caps)) }
	engine.All(v.re.program, engine.Units[E](s), n, listeners.Observe(each), listeners.Checkpoint)
	return out.Result()
}
