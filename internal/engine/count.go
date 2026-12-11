// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

// A repetition too long to be written out is counted. One frame stands for all the counts of a body of one character
// that are left to try. Its register holds where the least count ends for OpFewer, and the count so far for OpMore.

// repeat runs the instructions of a count. Keeps them out of the loop that runs the others, which they would slow.
func repeat[M mode, T Unit](m *Machine, p *Code, inst *Inst, pc int, s []T, pos int) (int, int, bool) {
	ok := true
	switch inst.Op { //nolint:exhaustive // only the opcodes of a count come here
	case OpCount:
		pos, ok = countRange[M](m, p, inst, pc, s, pos)
		pc += CountInsts
	case OpFewer:
		pos = fewer[M](m, p, pc, s, pos)
		pc++
	case OpMore:
		pos, ok = more[M](m, p, pc, s, pos)
		pc++
	case OpLoop:
		m.setReg(inst.Arg, 0)
		pc++
	case OpLoopHead:
		pc = m.head(p, inst, pc, pos)
	default:
		ok = m.iterate(p, inst, pos)
		pc = inst.Out
	}
	return pc, pos, ok
}

func countRange[M mode, T Unit](m *Machine, p *Code, inst *Inst, pc int, s []T, pos int) (int, bool) {
	one := &p.Insts[pc+1]
	floor, taken := advance[M](p, one, s, pos, inst.Arg)
	switch {
	case taken < inst.Arg:
		return pos, false
	case p.Insts[pc+2].Op == OpMore:
		if inst.Arg2 != inst.Arg {
			m.setReg(inst.Out, inst.Arg)
			m.stack = append(m.stack, frame{frameBranch, pc + 2, floor})
		}
		return floor, true
	}
	most := inst.Arg2 - inst.Arg
	if inst.Arg2 < 0 {
		most = -1
	}
	end, _ := advance[M](p, one, s, floor, most)
	if end > floor {
		m.setReg(inst.Out, floor)
		m.stack = append(m.stack, frame{frameBranch, pc + 2, end})
	}
	return end, true
}

// advance takes from pos the characters that one takes, no more than most of them unless most is below zero, and
// returns where they end and how many it took.
func advance[M mode, T Unit](p *Code, one *Inst, s []T, pos, most int) (int, int) {
	taken := 0
	for ; taken != most; taken++ {
		r, w := next[M](s, pos)
		if w == 0 || !p.accepts(one, r) {
			break
		}
		pos += w
	}
	return pos, taken
}

// fewer goes on from pos, where the last count tried ends, with one character fewer.
func fewer[M mode, T Unit](m *Machine, p *Code, pc int, s []T, pos int) int {
	floor := m.regs[p.Insts[pc-2].Out]
	start := lastStart[M](s, floor, pos)
	if start > floor {
		m.stack = append(m.stack, frame{frameBranch, pc, start})
	}
	return start
}

// lastStart returns where the character that ends at end starts, as reading on from floor takes it.
func lastStart[M mode, T Unit](s []T, floor, end int) int {
	_, width := prev[M](s, end)
	start := end - width
	// Reading back can join units into one character that reading on from floor takes apart.
	if start >= floor {
		if _, ahead := next[M](s, start); start+ahead == end {
			return start
		}
	}
	for pos := floor; ; {
		_, w := next[M](s, pos)
		if pos+w >= end {
			return pos
		}
		pos += w
	}
}

// more goes on from pos, where the last count tried ends, with one character more.
func more[M mode, T Unit](m *Machine, p *Code, pc int, s []T, pos int) (int, bool) {
	counter := &p.Insts[pc-2]
	r, w := next[M](s, pos)
	if w == 0 || !p.accepts(&p.Insts[pc-1], r) {
		return pos, false
	}
	// Avoids a frame for each character, as the frame of OpCount restores the register once nothing returns here.
	m.regs[counter.Out]++
	if counter.Arg2 < 0 || m.regs[counter.Out] < counter.Arg2 {
		m.stack = append(m.stack, frame{frameBranch, pc, pos + w})
	}
	return pos + w, true
}

func (m *Machine) setReg(reg, value int) {
	m.stack = append(m.stack, frame{frameReg, reg, m.regs[reg]})
	m.regs[reg] = value
}

// head returns where a loop goes on from its head, which keeps a frame for the other way where it can go both.
func (m *Machine) head(p *Code, inst *Inst, pc, pos int) int {
	done := m.regs[inst.Arg]
	switch {
	case done < p.Insts[pc-1].Arg2:
		return pc + 1
	case inst.Arg2 >= 0 && done >= inst.Arg2:
		// The way that is not the body is out of the loop.
		if inst.Out == pc+1 {
			return inst.Alt
		}
		return inst.Out
	}
	m.stack = append(m.stack, frame{frameBranch, inst.Alt, pos})
	return inst.Out
}

// iterate counts an iteration of a loop that ends at pos, and reports false if the iteration is not to count.
func (m *Machine) iterate(p *Code, inst *Inst, pos int) bool {
	done := m.regs[inst.Arg]
	if inst.Arg2 != 0 && pos == m.regs[inst.Arg+1] && done >= p.Insts[inst.Out-1].Arg2 {
		return false
	}
	m.setReg(inst.Arg, done+1)
	return true
}
