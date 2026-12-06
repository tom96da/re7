// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"unicode/utf8"

	"github.com/tom96da/re7/internal/ast"
)

const unset = -1

type frameKind uint8

const (
	frameBranch frameKind = iota // Resume at pc a, position b.
	frameCap                     // Restore capture slot a to b.
	frameReg                     // Restore register a to b.
)

type frame struct {
	kind frameKind
	a, b int
}

// Machine holds the working state of a match. It is reused between matches so that matching does not
// allocate; one Machine serves one match at a time.
type Machine struct {
	caps  []int
	regs  []int
	stack []frame
}

func NewMachine(p *Prog) *Machine {
	return &Machine{
		caps: make([]int, slotsPerGroup*(p.NumGroups+1)),
		regs: make([]int, p.numRegs),
	}
}

// Caps returns the capture positions of the last successful Exec as start and end pairs, with -1 for a
// group that did not take part. The slice is valid until the next Exec.
func (m *Machine) Caps() []int { return m.caps }

// Exec looks for the leftmost match in s that starts at from or later; the positions are then in m.Caps().
// A from outside s finds nothing.
func (p *Prog) Exec(m *Machine, s string, from int) bool {
	if from < 0 || from > len(s) {
		return false
	}
	for i := range m.caps {
		m.caps[i] = unset
	}
	for pos := from; ; {
		if m.run(p, s, pos) {
			return true
		}
		if pos >= len(s) {
			return false
		}
		_, w := next(s, pos)
		pos += w
	}
}

// run tries to match at start. A failed run leaves m.caps as it found them.
//
//nolint:cyclop,funlen // one switch over the opcodes keeps dispatch in one place
func (m *Machine) run(p *Prog, s string, start int) bool {
	m.stack = m.stack[:0]
	pc, pos := 0, start
	for {
		inst := &p.Insts[pc]
		ok := true
		switch inst.Op {
		case OpRune:
			r, w := next(s, pos)
			ok = w > 0 && r == inst.Rune
			pos += w
			pc++
		case OpRuneFold:
			r, w := next(s, pos)
			ok = w > 0 && foldEqual(r, inst.Rune)
			pos += w
			pc++
		case OpAny:
			_, w := next(s, pos)
			ok = w > 0
			pos += w
			pc++
		case OpClass:
			r, w := next(s, pos)
			ok = w > 0 && p.Sets[inst.Arg].Contains(r)
			pos += w
			pc++
		case OpSplit:
			m.stack = append(m.stack, frame{frameBranch, inst.Alt, pos})
			pc = inst.Out
		case OpJmp:
			pc = inst.Out
		case OpSave:
			m.setCap(inst.Arg, pos)
			pc++
		case OpAssert:
			ok = check(inst.Assert, s, pos)
			pc++
		case OpResetCaps:
			for slot := inst.Arg; slot < inst.Arg2; slot++ {
				m.setCap(slot, unset)
			}
			pc++
		case OpLoopMark:
			m.stack = append(m.stack, frame{frameReg, inst.Arg, m.regs[inst.Arg]})
			m.regs[inst.Arg] = pos
			pc++
		case OpLoopCheck:
			ok = pos != m.regs[inst.Arg]
			pc++
		case OpMatch:
			return true
		}
		if !ok {
			var more bool
			if pc, pos, more = m.backtrack(); !more {
				return false
			}
		}
	}
}

func (m *Machine) setCap(slot, pos int) {
	if m.caps[slot] == pos {
		return
	}
	m.stack = append(m.stack, frame{frameCap, slot, m.caps[slot]})
	m.caps[slot] = pos
}

// backtrack undoes changes back to the most recent branch and returns where to resume.
func (m *Machine) backtrack() (int, int, bool) {
	for len(m.stack) > 0 {
		f := m.stack[len(m.stack)-1]
		m.stack = m.stack[:len(m.stack)-1]
		switch f.kind {
		case frameBranch:
			return f.a, f.b, true
		case frameCap:
			m.caps[f.a] = f.b
		case frameReg:
			m.regs[f.a] = f.b
		}
	}
	return 0, 0, false
}

func check(a ast.Assertion, s string, pos int) bool {
	switch a {
	case ast.AssertBeginText:
		return pos == 0
	case ast.AssertEndText:
		return pos == len(s)
	case ast.AssertBeginLine:
		if pos == 0 {
			return true
		}
		r, _ := utf8.DecodeLastRuneInString(s[:pos])
		return isLineTerminator(r)
	case ast.AssertEndLine:
		r, w := next(s, pos)
		return w == 0 || isLineTerminator(r)
	case ast.AssertWordBoundary:
		return wordBefore(s, pos) != wordAfter(s, pos)
	case ast.AssertNotWordBoundary:
		return wordBefore(s, pos) == wordAfter(s, pos)
	}
	return false
}

func isLineTerminator(r rune) bool {
	return r == '\n' || r == '\r' || r == '\u2028' || r == '\u2029'
}

func isWordByte(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

func wordBefore(s string, pos int) bool { return pos > 0 && isWordByte(s[pos-1]) }

func wordAfter(s string, pos int) bool { return pos < len(s) && isWordByte(s[pos]) }
