// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package re7

import (
	"unsafe"

	"github.com/tom96da/re7/internal/engine"
	"github.com/tom96da/re7/internal/parse"
)

// ReplaceAll refers to groups as the dialect of the pattern does, as $1 does in Go's syntax.
func (v View[E, S]) ReplaceAll(src, repl []S) []S {
	parts, names := v.template(repl)
	return v.replace(src, func(dst []S, loc []int) []S { return appendParts(dst, parts, repl, src, loc, names) })
}

func (v View[E, S]) ReplaceAllLiteral(src, repl []S) []S {
	return v.replace(src, func(dst []S, _ []int) []S { return append(dst, repl...) })
}

func (v View[E, S]) ReplaceAllFunc(src []S, repl func([]S) []S) []S {
	return v.replace(src, func(dst []S, loc []int) []S { return append(dst, repl(part(src, loc))...) })
}

func (v View[E, S]) Expand(dst, template, src []S, match []int) []S {
	parts, names := v.template(template)
	return appendParts(dst, parts, template, src, match, names)
}

func (v View[E, S]) template(repl []S) ([]parse.TemplatePart, []string) {
	spec, _ := parse.SpecOf(v.re.source)
	names := engine.Names(&v.re.program)
	return parse.ReadTemplate(spec.Template, repl, engine.Latin1Text[E](), v.re.NumSubexp(), names != nil), names
}

func (v View[E, S]) replace(src []S, repl func(dst []S, loc []int) []S) []S {
	var out []S
	copied := 0
	engine.All(&v.re.program, engine.Units[E](src), -1, func(caps []int) {
		out = append(out, src[copied:caps[0]]...)
		out = repl(out, caps)
		copied = caps[1]
	})
	return append(out, src[copied:]...)
}

// A group that match does not locate holds nothing.
func appendParts[S byte | uint16](
	dst []S, parts []parse.TemplatePart, template, src []S, match []int, names []string,
) []S {
	for _, p := range parts {
		switch p.Kind {
		case parse.PartText:
			dst = append(dst, template[p.From:p.To]...)
		case parse.PartGroup:
			dst = appendGroup(dst, src, match, p.Group)
		case parse.PartName:
			for group, name := range names {
				// A group without a name has the empty one, which no reference means.
				if name == p.Name && name != "" && group*slotsPerGroup < len(match) && match[group*slotsPerGroup] >= 0 {
					dst = appendGroup(dst, src, match, group)
					break
				}
			}
		case parse.PartBefore:
			dst = append(dst, src[:match[0]]...)
		case parse.PartAfter:
			dst = append(dst, src[match[1]:]...)
		}
	}
	return dst
}

func appendGroup[S byte | uint16](dst, src []S, match []int, group int) []S {
	if low := slotsPerGroup * group; low+1 < len(match) && match[low] >= 0 {
		dst = append(dst, src[match[low]:match[low+1]]...)
	}
	return dst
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
	return text(re.utf8().replace(engine.Bytes(src), func(dst []byte, loc []int) []byte {
		return append(dst, repl(src[loc[0]:loc[1]])...)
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
