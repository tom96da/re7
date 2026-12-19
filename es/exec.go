// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"github.com/tom96da/re7/internal/engine"
)

// ExecArray is RegExpExecArray of TypeScript. A group with no text is nil in Items.
// Groups is nil unless a group has a name. Indices and IndexGroups are nil unless the d flag is set.
type ExecArray[S any] struct {
	Items       [][]S
	Index       int
	Input       []S
	Groups      []Group[S]
	Indices     [][2]int
	IndexGroups []IndexGroup
}

// Group is a named group of a match. A nil Value is undefined.
type Group[S any] struct {
	Name  string
	Value []S
}

// IndexGroup is where a named group is. Start and End are -1 for no text.
type IndexGroup struct {
	Name       string
	Start, End int
}

// Exec looks for a match, from lastIndex if r is global or sticky, and returns nil for none.
func (v View[E, S]) Exec(text []S) *ExecArray[S] {
	// Avoids a result on the heap for a caller that drops it.
	var out ExecArray[S]
	if v.execInto(&out, text) {
		return &out
	}
	return nil
}

func (v View[E, S]) execInto(out *ExecArray[S], text []S) bool {
	// Avoids making Exec too large to inline, which would put its result on the heap.
	listeners := v.listen()
	caps, found := v.scan(&listeners, text)
	if found {
		v.fillResult(out, caps, text)
	}
	return found
}

// Test reports whether Exec would find a match.
func (v View[E, S]) Test(text []S) bool {
	listeners := v.listen()
	_, found := v.scan(&listeners, text)
	return found
}

// Search gives the position of the first match from 0, or -1, and leaves lastIndex as it was.
func (v View[E, S]) Search(text []S) int {
	listeners := v.listen()
	previous := v.r.lastIndex
	v.r.lastIndex = 0
	caps, found := v.scan(&listeners, text)
	v.r.lastIndex = previous
	if !found {
		return -1
	}
	return caps[0]
}

func (v View[E, S]) fillResult(out *ExecArray[S], caps []int, text []S) {
	groups := len(caps) / engine.SlotsPerGroup
	out.Items, out.Index, out.Input = make([][]S, groups), caps[0], text
	for group := range groups {
		if from, to := caps[engine.SlotsPerGroup*group], caps[engine.SlotsPerGroup*group+1]; from >= 0 {
			out.Items[group] = piece(text, from, to)
		}
	}
	out.Groups = v.namedGroups(out.Items)
	if v.r.flags.has(HasIndices) {
		out.Indices = make([][2]int, groups)
		for group := range groups {
			out.Indices[group] = [2]int{caps[engine.SlotsPerGroup*group], caps[engine.SlotsPerGroup*group+1]}
		}
		out.IndexGroups = v.indexGroups(caps)
	}
}

// namedGroups is the groups object, where the group of a name that took part counts.
func (v View[E, S]) namedGroups(items [][]S) []Group[S] {
	named := engine.NamedGroups(v.r.re.Program())
	if len(named) == 0 {
		return nil
	}
	out := make([]Group[S], len(named))
	for i, group := range named {
		out[i].Name = group.Name
		for _, number := range group.Numbers {
			if items[number] != nil {
				out[i].Value = items[number]
				break
			}
		}
	}
	return out
}

func (v View[E, S]) indexGroups(caps []int) []IndexGroup {
	named := engine.NamedGroups(v.r.re.Program())
	if len(named) == 0 {
		return nil
	}
	out := make([]IndexGroup, len(named))
	for i := range named {
		start, end := named[i].Find(caps)
		out[i] = IndexGroup{Name: named[i].Name, Start: start, End: end}
	}
	return out
}

// piece is the text between two positions, and is not nil even when empty, as nil is undefined.
func piece[S any](text []S, from, to int) []S {
	if from == to {
		return []S{}
	}
	return text[from:to:to]
}
