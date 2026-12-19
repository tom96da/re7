// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"github.com/tom96da/re7"
	"github.com/tom96da/re7/internal/blocks"
	"github.com/tom96da/re7/internal/emit"
	"github.com/tom96da/re7/internal/engine"
	"github.com/tom96da/re7/internal/parse"
)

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

// ReplacerArgs is the arguments of a function that makes a replacement. Match and Captures are parts of the text.
type ReplacerArgs[S any] struct {
	Match    []S
	Captures [][]S
	Offset   int
	Input    []S
	Groups   []Group[S]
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
