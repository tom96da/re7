// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"iter"

	"github.com/tom96da/re7"
	"github.com/tom96da/re7/internal/blocks"
	"github.com/tom96da/re7/internal/emit"
	"github.com/tom96da/re7/internal/engine"
	"github.com/tom96da/re7/internal/parse"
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

// loopCheckpointEvery is how many searches of a loop over matches go between two calls of the checkpoint.
const loopCheckpointEvery = 64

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

func (v View[E, S]) advance(text []S, pos int) int {
	return engine.Step(v.r.re.Program(), engine.Units[E](text), pos)
}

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

// Split is what Symbol.split does, with a negative limit for none. It leaves lastIndex as it was.
func (v View[E, S]) Split(text []S, limit int) [][]S {
	base := v.base
	base.Hooks = v.Hooks
	return base.Split(text, limit)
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

// templateReader reads a replacement for the first match and not for a text without one.
type templateReader[E engine.Unit, S byte | uint16] struct {
	re          *re7.Regexp
	replacement []S
	names       []string
	parts       []parse.TemplatePart
	plain       [1]parse.TemplatePart
	done, whole bool
}

// read returns the parts of the replacement, which are the one part if it stands for itself. Keeps the check at each
// match within the budget of inlining, by leaving the reading to load.
func (t *templateReader[E, S]) read() []parse.TemplatePart {
	if !t.done {
		t.load()
	}
	if t.whole {
		// Keeps the reader on the stack, as it holds no pointer to its own array.
		return t.plain[:]
	}
	return t.parts
}

func (t *templateReader[E, S]) load() {
	t.done = true
	t.names = engine.Names(t.re.Program())
	// Avoids reading a replacement that stands for itself.
	if parse.Plain(t.replacement, templateMarks) {
		t.plain[0] = parse.TemplatePart{Kind: parse.PartText, To: len(t.replacement)}
		t.whole = true
		return
	}
	t.parts = parse.ReadTemplate(template, t.replacement, engine.Latin1Text[E](), t.re.NumSubexp(), t.names != nil)
}

// Replace is what Symbol.replace does with a string, whose $ patterns stand for the match and its groups.
func (v View[E, S]) Replace(text, replacement []S) []S {
	listeners := v.listen()
	if listeners.Result != nil {
		v.giveReplacement(&listeners, text, replacement)
		return nil
	}
	reader := templateReader[E, S]{re: v.r.re, replacement: replacement}
	out := blocks.NewUnits[S](len(text))
	next := 0
	// Avoids a list of the matches, which are read at once unless a listener of matches may search with r.
	v.eachMatch(&listeners, listeners.Match == nil, text, func(caps []int) {
		parts := reader.read()
		if caps[0] >= next {
			out.Add(text[next:caps[0]])
			out.Put(parse.AppendParts(out.Dst(), parts, replacement, text, caps, reader.names))
			next = caps[1]
		}
	})
	// Avoids the blocks for a text without a match, which a call on a short text would show.
	if !reader.done {
		return blocks.Clone(text)
	}
	out.Add(text[next:])
	return out.Trimmed()
}

// ReplaceFunc takes the replacement of each match from a function. All the matches are found before its first call,
// so a panic of the function passes through with nothing of r held, and r stays as the search left it. With a listener
// of the result, the text before a match comes before the call for it, and what the function returns after.
func (v View[E, S]) ReplaceFunc(text []S, replacer func(ReplacerArgs[S]) []S) []S {
	listeners := v.listen()
	// The function may search with the same Regexp, so all the matches are found before its first call.
	var all []int
	slots := engine.SlotsPerGroup * (v.r.re.NumSubexp() + 1)
	// Avoids a slice for each match.
	v.eachMatch(&listeners, listeners.Match == nil, text, func(caps []int) { all = append(all, caps...) })
	call := func(caps []int) []S {
		var array ExecArray[S]
		v.fillResult(&array, caps, text)
		return replacer(ReplacerArgs[S]{
			Match: array.Items[0], Captures: array.Items[1:], Offset: array.Index, Input: text, Groups: array.Groups,
		})
	}
	if listeners.Result != nil {
		out := emit.Emitter[S]{Result: listeners.Result}
		next := 0
		for i := 0; i < len(all); i += slots {
			caps := all[i : i+slots : i+slots]
			if caps[0] < next {
				continue
			}
			out.Text(next, caps[0])
			// The function may add pieces of its own, so what waits is given before it runs.
			out.Flush()
			out.Units(call(caps))
			next = caps[1]
		}
		out.Text(next, len(text))
		out.Flush()
		return nil
	}
	out := blocks.NewUnits[S](len(text))
	next := 0
	for i := 0; i < len(all); i += slots {
		caps := all[i : i+slots : i+slots]
		if caps[0] < next {
			continue
		}
		// The function may change the text, so the runs of it are copied.
		out.Put(append(out.Dst(), text[next:caps[0]]...))
		out.Put(append(out.Dst(), call(caps)...))
		next = caps[1]
	}
	// No function runs after this, so the rest of the text can stay where it is.
	out.Add(text[next:])
	return out.Trimmed()
}

// giveReplacement gives the result of Replace to the listener of the result.
func (v View[E, S]) giveReplacement(listeners *emit.Listeners[S], text, replacement []S) {
	reader := templateReader[E, S]{re: v.r.re, replacement: replacement}
	out := emit.Emitter[S]{Result: listeners.Result}
	next := 0
	// A listener of the result may search with r, so the positions are not in the buffer of r.
	v.eachMatch(listeners, false, text, func(caps []int) {
		parts := reader.read()
		if caps[0] >= next {
			out.Text(next, caps[0])
			parse.EachPart(parts, reader.names, caps, len(text), out.Text, out.Replacement)
			next = caps[1]
		}
	})
	out.Text(next, len(text))
	out.Flush()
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
