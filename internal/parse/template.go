// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package parse

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/tom96da/re7/internal/engine"
)

type PartKind uint8

const (
	PartText PartKind = iota
	PartGroup
	PartName
	PartBefore
	PartAfter
)

type TemplatePart struct {
	Kind     PartKind
	From, To int
	Group    int
	Name     string
}

type encoding uint8

const (
	encodingUTF8 encoding = iota
	encodingLatin1
	encodingUTF16
)

const previewParts = 4

// TemplateCursor reads a replacement template of any encoding as characters, with positions in units.
// Reset takes a position that Pos returned or one after an ASCII character. Rune must not be called at the
// end. Eat takes an ASCII token, Slice gives UTF-8, and group 0 is the match.
type TemplateCursor struct {
	Groups int // Does not count group 0.
	Named  bool

	narrow []byte
	wide   []uint16
	kind   encoding
	end    int
	pos    int
	parts  []TemplatePart
	room   [previewParts]TemplatePart
}

// Plain reports whether template holds none of the bytes in marks, so that it stands for itself. A dialect without
// marks has no template that is plain.
func Plain[S byte | uint16](template []S, marks string) bool {
	if marks == "" {
		return false
	}
	for _, unit := range template {
		if unit < utf8.RuneSelf && strings.IndexByte(marks, byte(unit)) >= 0 {
			return false
		}
	}
	return true
}

// ReadTemplate lets read say what the template stands for. A nil read makes it stand for itself.
// The bytes are Latin-1 if latin1 is set. Otherwise they are UTF-8.
func ReadTemplate[S byte | uint16](
	read func(c *TemplateCursor), template []S, latin1 bool, groups int, named bool,
) []TemplatePart {
	c := &TemplateCursor{Groups: groups, Named: named, end: len(template)}
	// Avoids allocating the parts of a short template.
	c.parts = c.room[:0]
	switch t := any(template).(type) {
	case []uint16:
		c.wide, c.kind = t, encodingUTF16
	case []byte:
		c.narrow = t
		if latin1 {
			c.kind = encodingLatin1
		}
	}
	if read == nil {
		c.Text(0, c.end)
	} else {
		read(c)
	}
	return c.parts
}

func (c *TemplateCursor) Done() bool { return c.pos >= c.end }

func (c *TemplateCursor) Pos() int { return c.pos }

func (c *TemplateCursor) Reset(pos int) { c.pos = pos }

func (c *TemplateCursor) Peek() (rune, bool) {
	r, width := c.at(c.pos)
	return r, width > 0
}

func (c *TemplateCursor) Rune() rune {
	r, width := c.at(c.pos)
	c.pos += width
	return r
}

func (c *TemplateCursor) Eat(token string) bool {
	pos := c.pos
	for i := range len(token) {
		if r, width := c.at(pos); width == 0 || r != rune(token[i]) {
			return false
		}
		pos++
	}
	c.pos = pos
	return true
}

func (c *TemplateCursor) Slice(from, to int) string {
	if c.kind == encodingUTF8 {
		return string(c.narrow[from:to])
	}
	var out []byte
	for pos := from; pos < to; {
		r, width := c.at(pos)
		out = utf8.AppendRune(out, r)
		pos += width
	}
	return string(out)
}

func (c *TemplateCursor) Text(from, to int) {
	if from < to {
		c.parts = append(c.parts, TemplatePart{Kind: PartText, From: from, To: to})
	}
}

func (c *TemplateCursor) Group(n int) {
	c.parts = append(c.parts, TemplatePart{Kind: PartGroup, Group: n})
}

func (c *TemplateCursor) Name(name string) {
	c.parts = append(c.parts, TemplatePart{Kind: PartName, Name: name})
}

func (c *TemplateCursor) Before() { c.parts = append(c.parts, TemplatePart{Kind: PartBefore}) }

func (c *TemplateCursor) After() { c.parts = append(c.parts, TemplatePart{Kind: PartAfter}) }

// at returns the character at pos and its width, which is 0 at the end.
func (c *TemplateCursor) at(pos int) (rune, int) {
	if pos >= c.end {
		return 0, 0
	}
	switch c.kind {
	case encodingUTF16:
		r := rune(c.wide[pos])
		if utf16.IsSurrogate(r) && pos+1 < c.end {
			if joined := utf16.DecodeRune(r, rune(c.wide[pos+1])); joined != utf8.RuneError {
				return joined, pairWidth
			}
		}
		return r, 1
	case encodingLatin1:
		return rune(c.narrow[pos]), 1
	case encodingUTF8:
	}
	return utf8.DecodeRune(c.narrow[pos:])
}

const pairWidth = 2

// AppendParts appends to dst what parts, read from template, stand for in the match of src. A group that match does
// not locate holds nothing.
func AppendParts[S byte | uint16](dst []S, parts []TemplatePart, template, src []S, match []int, names []string) []S {
	for _, p := range parts {
		switch p.Kind {
		case PartText:
			dst = append(dst, template[p.From:p.To]...)
		case PartGroup:
			if from, to, ok := groupRange(match, p.Group); ok {
				dst = append(dst, src[from:to]...)
			}
		case PartName:
			if group := namedGroup(names, p.Name, match); group >= 0 {
				from, to, _ := groupRange(match, group)
				dst = append(dst, src[from:to]...)
			}
		case PartBefore:
			dst = append(dst, src[:match[0]]...)
		case PartAfter:
			dst = append(dst, src[match[1]:]...)
		}
	}
	return dst
}

// EachPart gives run the parts of the text, and literal the parts of the template, that parts stand for in caps, in
// order. A group that caps does not locate gives none.
func EachPart(parts []TemplatePart, names []string, caps []int, length int, run, literal func(start, end int)) {
	for _, p := range parts {
		switch p.Kind {
		case PartText:
			literal(p.From, p.To)
		case PartGroup:
			if start, end, ok := groupRange(caps, p.Group); ok {
				run(start, end)
			}
		case PartName:
			if group := namedGroup(names, p.Name, caps); group >= 0 {
				start, end, _ := groupRange(caps, group)
				run(start, end)
			}
		case PartBefore:
			run(0, caps[0])
		case PartAfter:
			run(caps[1], length)
		}
	}
}

// groupRange is where group is in match, or false if match does not locate it.
func groupRange(match []int, group int) (int, int, bool) {
	if low := engine.SlotsPerGroup * group; low+1 < len(match) && match[low] >= 0 {
		return match[low], match[low+1], true
	}
	return 0, 0, false
}

// namedGroup is the first group with the name that match locates, or -1.
func namedGroup(names []string, name string, match []int) int {
	for group, other := range names {
		// A group without a name has the empty one, which no reference means.
		if other == name && other != "" {
			if _, _, ok := groupRange(match, group); ok {
				return group
			}
		}
	}
	return -1
}
