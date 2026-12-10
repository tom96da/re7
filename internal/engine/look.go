// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

// Reuses the kinds of frame to keep lookaround out of backtracking.
func (m *Machine) look(inst *Inst, pc, pos int) (int, int, bool) {
	// A body cannot be entered again before it ends, so no frame has to restore its registers.
	depth, start := inst.Arg, inst.Arg+1
	switch inst.Op { //nolint:exhaustive // only the opcodes of a lookaround come here
	case OpLook:
		m.regs[depth], m.regs[start] = len(m.stack), pos
		// Backtracking passes over this frame, which restores nothing that is in use.
		m.stack = append(m.stack, frame{frameReg, start, pos})
	case OpNot:
		m.regs[depth] = len(m.stack)
		// A body that fails comes here, which is where a negative lookaround succeeds.
		m.stack = append(m.stack, frame{frameBranch, inst.Out, pos})
	case OpLookEnd:
		m.cut(m.regs[depth])
		return pc + 1, m.regs[start], true
	default:
		m.undo(m.regs[depth])
		return pc, pos, false
	}
	return pc + 1, pos, true
}

// cut drops the frame at base and the branches above it, so that nothing goes back into a body that
// matched. The frames that undo its changes stay.
func (m *Machine) cut(base int) {
	kept := base
	for _, f := range m.stack[base+1:] {
		if f.kind == frameCap || f.kind == frameReg {
			m.stack[kept] = f
			kept++
		}
	}
	m.stack = m.stack[:kept]
}

// undo drops the frame at base and those above it, restoring what they hold.
func (m *Machine) undo(base int) {
	for i := len(m.stack) - 1; i > base; i-- {
		switch f := m.stack[i]; f.kind {
		case frameCap:
			m.caps[f.a] = f.b
		case frameReg:
			m.regs[f.a] = f.b
		case frameBranch:
		}
	}
	m.stack = m.stack[:base]
}

// behind matches inst against what ends at pos, and returns where that starts.
func behind[M mode, T Unit](p *Code, inst *Inst, caps []int, s []T, pos int) (int, bool) {
	if inst.Op == OpBackref || inst.Op == OpBackrefFold {
		return matchAgainBehind[M](p, inst, caps, s, pos)
	}
	if pos == 0 {
		return pos, false
	}
	r, width := prev[M](s, pos)
	return pos - width, p.accepts(inst, r)
}

// accepts reports whether an instruction that consumes one character takes r.
func (p *Code) accepts(inst *Inst, r rune) bool {
	switch inst.Op { //nolint:exhaustive // only the opcodes that consume one character come here
	case OpRune:
		return r == inst.Rune
	case OpRuneFold:
		return foldEqual(r, inst.Rune)
	case OpClass:
		return p.Sets[inst.Arg].Contains(r)
	default:
		return true
	}
}
