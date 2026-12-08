// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import "github.com/tom96da/re7/internal/ast"

// look emits a body that consumes nothing.
func (c *compiler) look(n *ast.Node) error {
	open, end := OpLook, OpLookEnd
	if n.Negate {
		open, end = OpNot, OpNotEnd
	}
	// The end of the body learns from these how deep the stack was and where the body started.
	reg := c.register()
	c.register()
	outer := c.backward
	c.backward = n.Behind
	defer func() { c.backward = outer }()
	start := c.emit(Inst{Op: open, Arg: reg})
	if err := c.node(n.Subs[0]); err != nil {
		return err
	}
	c.emit(Inst{Op: end, Arg: reg})
	c.prog.Insts[start].Out = c.pc()
	return nil
}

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
		if f.kind != frameBranch {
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
