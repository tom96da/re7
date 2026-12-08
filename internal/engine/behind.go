// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import "github.com/tom96da/re7/internal/ast"

// backInsts is the length of OpBack with the instruction it applies to.
const backInsts = 2

// back marks the next instruction to match what ends at the position, if the body is read backward.
func (c *compiler) back() {
	if c.backward {
		c.emit(Inst{Op: OpBack})
	}
}

func (c *compiler) group(n *ast.Node) error {
	first, second := slotsPerGroup*n.Index, slotsPerGroup*n.Index+1
	// A body read backward reaches the end of the group first.
	if c.backward {
		first, second = second, first
	}
	c.emit(Inst{Op: OpSave, Arg: first})
	if err := c.node(n.Subs[0]); err != nil {
		return err
	}
	c.emit(Inst{Op: OpSave, Arg: second})
	return nil
}

// behind matches inst against what ends at pos, and returns where that starts.
func behind[M mode, T Unit](p *Prog, inst *Inst, caps []int, s []T, pos int) (int, bool) {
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
func (p *Prog) accepts(inst *Inst, r rune) bool {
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
