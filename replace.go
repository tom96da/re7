// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package re7

import (
	"unsafe"

	"github.com/tom96da/re7/internal/blocks"
	"github.com/tom96da/re7/internal/emit"
	"github.com/tom96da/re7/internal/engine"
	"github.com/tom96da/re7/internal/parse"
)

// ReplaceAll refers to groups as the dialect of the pattern does, as $1 does in Go's syntax.
func (v View[E, S]) ReplaceAll(src, repl []S) []S {
	listeners := v.listen()
	// Avoids reading a template that stands for itself.
	if spec, _ := parse.SpecOf(v.re.source); parse.Plain(repl, spec.TemplateMarks) {
		return v.replaceLiteral(&listeners, src, repl)
	}
	parts, names := v.template(repl)
	if listeners.Result != nil {
		v.giveReplacement(&listeners, src, func(out *emit.Emitter[S], caps []int) {
			parse.EachPart(parts, names, caps, len(src), out.Text, out.Replacement)
		})
		return nil
	}
	return v.replace(&listeners, src, func(dst []S, caps []int) []S {
		return parse.AppendParts(dst, parts, repl, src, caps, names)
	})
}

func (v View[E, S]) ReplaceAllLiteral(src, repl []S) []S {
	listeners := v.listen()
	return v.replaceLiteral(&listeners, src, repl)
}

func (v View[E, S]) replaceLiteral(listeners *emit.Listeners[S], src, repl []S) []S {
	if listeners.Result != nil {
		v.giveReplacement(listeners, src, func(out *emit.Emitter[S], _ []int) { out.Replacement(0, len(repl)) })
		return nil
	}
	return v.replace(listeners, src, func(dst []S, _ []int) []S { return append(dst, repl...) })
}

func (v View[E, S]) ReplaceAllFunc(src []S, repl func([]S) []S) []S {
	listeners := v.listen()
	if listeners.Result != nil {
		v.giveReplacement(&listeners, src, func(out *emit.Emitter[S], caps []int) {
			// The function may add pieces of its own, so what waits is given before it runs.
			out.Flush()
			out.Units(repl(matched(src, caps)))
		})
		return nil
	}
	return v.replace(&listeners, src, func(dst []S, caps []int) []S { return append(dst, repl(matched(src, caps))...) })
}

func (v View[E, S]) Expand(dst, template, src []S, match []int) []S {
	parts, names := v.template(template)
	return parse.AppendParts(dst, parts, template, src, match, names)
}

func (v View[E, S]) template(repl []S) ([]parse.TemplatePart, []string) {
	spec, _ := parse.SpecOf(v.re.source)
	names := engine.Names(&v.re.program)
	return parse.ReadTemplate(spec.Template, repl, engine.Latin1Text[E](), v.re.NumSubexp(), names != nil), names
}

func (v View[E, S]) replace(listeners *emit.Listeners[S], src []S, repl func(dst []S, caps []int) []S) []S {
	out := blocks.NewUnits[S](len(src))
	copied, found := 0, false
	engine.All(&v.re.program, engine.Units[E](src), -1, listeners.Observe(func(caps []int) {
		out.Add(src[copied:caps[0]])
		out.Put(repl(out.Dst(), caps))
		copied, found = caps[1], true
	}), listeners.Checkpoint)
	// Avoids the blocks for a text without a match, which is copied whole.
	if !found {
		return blocks.Clone(src)
	}
	out.Add(src[copied:])
	return out.Trimmed()
}

// giveReplacement gives the pieces of a replacement to the listener of the result, where each says what is written
// for a match.
func (v View[E, S]) giveReplacement(
	listeners *emit.Listeners[S], src []S, each func(out *emit.Emitter[S], caps []int),
) {
	out := emit.Emitter[S]{Result: listeners.Result}
	copied := 0
	engine.All(&v.re.program, engine.Units[E](src), -1, listeners.Observe(func(caps []int) {
		out.Text(copied, caps[0])
		each(&out, caps)
		copied = caps[1]
	}), listeners.Checkpoint)
	out.Text(copied, len(src))
	out.Flush()
}

// ReplaceAll refers to groups as the dialect of the pattern does, as $1 does in Go's syntax.
func (re *Regexp) ReplaceAll(src, repl []byte) []byte { return re.utf8().ReplaceAll(src, repl) }

func (re *Regexp) ReplaceAllString(src, repl string) string {
	return text(re.utf8().ReplaceAll(engine.Bytes(src), engine.Bytes(repl)))
}

func (re *Regexp) ReplaceAllLiteral(src, repl []byte) []byte {
	return re.utf8().ReplaceAllLiteral(src, repl)
}

func (re *Regexp) ReplaceAllLiteralString(src, repl string) string {
	return text(re.utf8().ReplaceAllLiteral(engine.Bytes(src), engine.Bytes(repl)))
}

func (re *Regexp) ReplaceAllFunc(src []byte, repl func([]byte) []byte) []byte {
	return re.utf8().ReplaceAllFunc(src, repl)
}

func (re *Regexp) ReplaceAllStringFunc(src string, repl func(string) string) string {
	return text(re.utf8().replace(&emit.Listeners[byte]{}, engine.Bytes(src), func(dst []byte, caps []int) []byte {
		return append(dst, repl(src[caps[0]:caps[1]])...)
	}))
}

func (re *Regexp) Expand(dst, template, src []byte, match []int) []byte {
	return re.utf8().Expand(dst, template, src, match)
}

func (re *Regexp) ExpandString(dst []byte, template, src string, match []int) []byte {
	return re.utf8().Expand(dst, engine.Bytes(template), engine.Bytes(src), match)
}

// text reads b as a string, so nothing else may hold b.
func text(b []byte) string {
	// Avoids copying the result.
	return unsafe.String(unsafe.SliceData(b), len(b)) //nolint:gosec // see the function comment
}
