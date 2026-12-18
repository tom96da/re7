// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"iter"

	"github.com/tom96da/re7"
	"github.com/tom96da/re7/internal/blocks"
	"github.com/tom96da/re7/internal/engine"
	"github.com/tom96da/re7/internal/parse"
)

// View is a Regexp for strings of one encoding, whose units are of type S. Positions, and lastIndex, are in units.
// A part of the text in a result is a subslice of the text passed in, cut at its end. An empty one lies nowhere in it.
type View[E engine.Unit, S byte | uint16] struct {
	r    *Regexp
	base re7.View[E, S]
}

type (
	Latin1View = View[engine.Latin1, byte]
	UTF16View  = View[uint16, uint16]
)

func (r *Regexp) Latin1() Latin1View { return Latin1View{r, r.re.Latin1()} }

func (r *Regexp) UTF16() UTF16View { return UTF16View{r, r.re.UTF16()} }

// run is RegExpBuiltinExec, with lastIndex set as ECMAScript says.
func (v View[E, S]) run(dst []int, text []S) ([]int, bool) {
	r := v.r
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
			dst, found = engine.AppendSubmatchIndexAt(dst, r.re.Program(), units, last)
		} else {
			dst, found = engine.AppendSubmatchIndex(dst, r.re.Program(), units, last)
		}
	}
	switch {
	case found && counts:
		r.lastIndex = dst[1]
	case !found && counts:
		r.lastIndex = 0
	}
	return dst, found
}

func (v View[E, S]) fillResult(out *ExecArray[S], caps []int, text []S) {
	groups := len(caps) / positionsPerGroup
	out.Items, out.Index, out.Input = make([][]S, groups), caps[0], text
	for group := range groups {
		if from, to := caps[positionsPerGroup*group], caps[positionsPerGroup*group+1]; from >= 0 {
			out.Items[group] = piece(text, from, to)
		}
	}
	out.Groups = v.namedGroups(out.Items)
	if v.r.flags.has(HasIndices) {
		out.Indices = make([][2]int, groups)
		for group := range groups {
			out.Indices[group] = [2]int{caps[positionsPerGroup*group], caps[positionsPerGroup*group+1]}
		}
		out.IndexGroups = v.indexGroups(out.Indices)
	}
}

// namedGroups is the groups object, where the group of a name that took part counts.
func (v View[E, S]) namedGroups(items [][]S) []Group[S] {
	if len(v.r.groups) == 0 {
		return nil
	}
	out := make([]Group[S], len(v.r.groups))
	for i, group := range v.r.groups {
		out[i].Name = group.name
		for _, number := range group.numbers {
			if items[number] != nil {
				out[i].Value = items[number]
				break
			}
		}
	}
	return out
}

func (v View[E, S]) indexGroups(indices [][2]int) []IndexGroup {
	if len(v.r.groups) == 0 {
		return nil
	}
	out := make([]IndexGroup, len(v.r.groups))
	for i, group := range v.r.groups {
		out[i] = IndexGroup{Name: group.name, Start: -1, End: -1}
		for _, number := range group.numbers {
			if indices[number][0] >= 0 {
				out[i].Start, out[i].End = indices[number][0], indices[number][1]
				break
			}
		}
	}
	return out
}

// scan is run with the positions in the buffer of r, which stay until the next scan.
func (v View[E, S]) scan(text []S) ([]int, bool) {
	caps, found := v.run(v.r.scratch[:0], text)
	v.r.scratch = caps
	return caps, found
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
	caps, found := v.scan(text)
	if found {
		v.fillResult(out, caps, text)
	}
	return found
}

// Test reports whether Exec would find a match.
func (v View[E, S]) Test(text []S) bool {
	_, found := v.scan(text)
	return found
}

func (v View[E, S]) advance(text []S, pos int) int {
	return engine.Step(v.r.re.Program(), engine.Units[E](text), pos)
}

// Match is what Symbol.match does: the first match, or all of them for a global r. It returns nil for none.
func (v View[E, S]) Match(text []S) *MatchArray[S] {
	if !v.r.flags.has(Global) {
		// Avoids copying the result to the heap.
		caps, found := v.scan(text)
		if !found {
			return nil
		}
		first := new(MatchArray[S])
		v.fillResult((*ExecArray[S])(first), caps, text)
		return first
	}
	v.r.lastIndex = 0
	items := blocks.NewItems[[]S]()
	for caps, found := v.run(nil, text); found; caps, found = v.run(caps[:0], text) {
		item := piece(text, caps[0], caps[1])
		items.Append(item)
		if len(item) == 0 {
			v.r.lastIndex = v.advance(text, v.r.lastIndex)
		}
	}
	all := items.Result()
	if all == nil {
		return nil
	}
	return &MatchArray[S]{Items: all, Index: -1}
}

// MatchAll is what Symbol.matchAll does, on a copy of r so that its lastIndex stays.
// A Regexp that is not global gives only the first.
func (v View[E, S]) MatchAll(text []S) iter.Seq[*ExecArray[S]] {
	return func(yield func(*ExecArray[S]) bool) {
		clone := *v.r
		clone.scratch = nil
		matcher := View[E, S]{&clone, v.base}
		for {
			caps, ok := matcher.scan(text)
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

// Search gives the position of the first match from 0, or -1, and leaves lastIndex as it was.
func (v View[E, S]) Search(text []S) int {
	previous := v.r.lastIndex
	v.r.lastIndex = 0
	caps, found := v.scan(text)
	v.r.lastIndex = previous
	if !found {
		return -1
	}
	return caps[0]
}

// Split is what Symbol.split does, with a negative limit for none. It leaves lastIndex as it was.
func (v View[E, S]) Split(text []S, limit int) [][]S { return v.base.Split(text, limit) }

// eachMatch gives yield the positions of each match that replace takes. With reuse they are in the buffer of r, and
// stay only until the next match.
func (v View[E, S]) eachMatch(reuse bool, text []S, yield func(caps []int)) {
	var buf []int
	if reuse {
		buf = v.r.scratch[:0]
	}
	if v.r.flags.has(Global) {
		v.r.lastIndex = 0
	}
	for {
		caps, found := v.run(buf, text)
		if reuse {
			v.r.scratch, buf = caps, caps[:0]
		}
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

// Replace is what Symbol.replace does with a string, whose $ patterns stand for the match and its groups.
func (v View[E, S]) Replace(text, replacement []S) []S {
	var (
		names []string
		parts []parse.TemplatePart
		plain [1]parse.TemplatePart
	)
	out := blocks.NewUnits[S](len(text))
	read := false
	next := 0
	// Avoids a list of the matches, as no code of the caller runs that could search with r.
	v.eachMatch(true, text, func(caps []int) {
		// Avoids reading the replacement for a text without a match, and one that stands for itself.
		if !read {
			names = engine.Names(v.r.re.Program())
			parts = v.readTemplate(replacement, &plain, names)
			read = true
		}
		if caps[0] >= next {
			out.Add(text[next:caps[0]])
			out.Put(parse.AppendParts(out.Dst(), parts, replacement, text, caps, names))
			next = caps[1]
		}
	})
	// Avoids the blocks for a text without a match, which a call on a short text would show.
	if !read {
		return blocks.Clone(text)
	}
	out.Add(text[next:])
	return out.Trimmed()
}

// ReplaceFunc takes the replacement of each match from a function. All the matches are found before its first call,
// so a panic of the function passes through with nothing of r held, and r stays as the search left it.
func (v View[E, S]) ReplaceFunc(text []S, replacer func(ReplacerArgs[S]) []S) []S {
	// The function may search with the same Regexp, so all the matches are found before its first call.
	var matches [][]int
	v.eachMatch(false, text, func(caps []int) { matches = append(matches, caps) })
	out := blocks.NewUnits[S](len(text))
	next := 0
	for _, caps := range matches {
		if caps[0] < next {
			continue
		}
		var array ExecArray[S]
		v.fillResult(&array, caps, text)
		// The function may change the text, so the runs of it are copied.
		out.Put(append(out.Dst(), text[next:caps[0]]...))
		out.Put(append(out.Dst(), replacer(ReplacerArgs[S]{
			Match: array.Items[0], Captures: array.Items[1:], Offset: array.Index, Input: text, Groups: array.Groups,
		})...))
		next = caps[1]
	}
	// No function runs after this, so the rest of the text can stay where it is.
	out.Add(text[next:])
	return out.Trimmed()
}

// readTemplate reads replacement, and gives a replacement that stands for itself as the one part in plain.
func (v View[E, S]) readTemplate(replacement []S, plain *[1]parse.TemplatePart, names []string) []parse.TemplatePart {
	if parse.Plain(replacement, templateMarks) {
		plain[0] = parse.TemplatePart{Kind: parse.PartText, To: len(replacement)}
		return plain[:]
	}
	return parse.ReadTemplate(template, replacement, engine.Latin1Text[E](), v.r.re.NumSubexp(), names != nil)
}

// piece is the text between two positions, and is not nil even when empty, as nil is undefined.
func piece[S any](text []S, from, to int) []S {
	if from == to {
		return []S{}
	}
	return text[from:to:to]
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

// MatchArray is RegExpMatchArray of TypeScript. For a global Regexp it holds all the matches, and Index is -1.
type MatchArray[S any] ExecArray[S]

// ReplacerArgs is the arguments of a function that makes a replacement. Match and Captures are parts of the text.
type ReplacerArgs[S any] struct {
	Match    []S
	Captures [][]S
	Offset   int
	Input    []S
	Groups   []Group[S]
}
