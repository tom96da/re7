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
		if m.counts.sets && !canEnter[M](m, p, s, pc, pos) {
			return pc, pos, false
		}
		// Avoids a step for the OpLoopHead, which always follows.
		pc, ok = m.head(p, pc+1, len(s)-pos)
	case OpLoopHead:
		pc, ok = m.head(p, pc, len(s)-pos)
	default:
		// Keeps the iteration that matched nothing out of line, as the call would keep the others from being counted
		// here.
		switch {
		case m.counts.sets:
			if !iterateSets[M](m, p, inst, s, pos) {
				return pc, pos, false
			}
		case inst.Arg2 != 0 && pos == m.regs[inst.Arg+1]:
			if !m.iterateEmpty(p, inst, len(s)-pos) {
				return pc, pos, false
			}
		default:
			m.setReg(inst.Arg, m.regs[inst.Arg]+1)
		}
		// Avoids a step for the OpLoopHead that the iteration goes back to.
		pc, ok = m.head(p, inst.Out, len(s)-pos)
	}
	return pc, pos, ok
}

func countRange[M mode, T Unit](m *Machine, p *Code, inst *Inst, pc int, s []T, pos int) (int, bool) {
	one := &p.Insts[pc+1]
	if m.counts.runs == nil {
		m.counts.runs = make([]stretch, p.NumRegs)
	}
	m.counted = true
	known := &m.counts.runs[inst.Out]
	// Each character takes a unit at least. Read from any position in the run, the characters end no later than the
	// run, as reading from inside a character of the run comes to the start of the next one.
	if known.closed && known.start <= pos && pos <= known.end && known.end-pos < inst.Arg {
		return pos, false
	}
	floor, taken := take[M](known, p, one, s, pos, inst.Arg)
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
	end, _ := take[M](known, p, one, s, floor, most)
	if end > floor {
		m.setReg(inst.Out, floor)
		m.stack = append(m.stack, frame{frameBranch, pc + 2, end})
	}
	return end, true
}

// stretch is what an OpCount last read of the text. A loop before the count can try it again from each position, and
// what follows it can send it back to the same characters, which would each time be read again.
type stretch struct {
	start, end int  // The units from start up to end are characters that the count takes, read from start.
	taken      int  // How many characters those are.
	closed     bool // The count does not take what begins at end, or the text ends there.
	set        bool
}

// take is advance with what known holds of the text, which it adds to.
func take[M mode, T Unit](known *stretch, p *Code, one *Inst, s []T, pos, most int) (int, int) {
	if known.set && pos < known.start {
		if end, taken, joined := join[M](known, p, one, s, pos, most); !joined {
			return end, taken
		}
	}
	// Characters of one unit each are counted by their units. Of others only all of the stretch are known.
	single := known.end-known.start == known.taken
	if !known.set || pos < known.start || pos > known.end || !single && pos != known.start {
		end, taken := advance[M](p, one, s, pos, most)
		*known = stretch{start: pos, end: end, taken: taken, closed: taken != most, set: true}
		return end, taken
	}
	have := known.taken - (pos - known.start)
	switch {
	case most >= 0 && have >= most && single:
		return pos + most, most
	case most >= 0 && have >= most:
		return advance[M](p, one, s, pos, most)
	case known.closed:
		return known.end, have
	}
	taken := extend[M](known, p, one, s, rest(most, have))
	return known.end, have + taken
}

// rest returns how many of most characters are left once taken are taken, where most below zero is any number.
func rest(most, taken int) int {
	if most < 0 {
		return most
	}
	return most - taken
}

// extend takes up to most more characters where the stretch ends, and returns how many it took.
func extend[M mode, T Unit](known *stretch, p *Code, one *Inst, s []T, most int) int {
	end, taken := advance[M](p, one, s, known.end, most)
	known.end, known.taken, known.closed = end, known.taken+taken, taken != most
	return taken
}

// join reads from pos, which is before the run, up to where the run begins, and no more than most characters unless
// most is below zero. If it comes to just there, the run begins at pos from then on, and join reports true. It
// returns where it came to and how many characters it took.
func join[M mode, T Unit](known *stretch, p *Code, one *Inst, s []T, pos, most int) (int, int, bool) {
	reached, taken := pos, 0
	for reached < known.start && taken != most {
		r, w := next[M](s, reached)
		if w == 0 || !p.accepts(one, r) {
			// The characters before the one that is not taken are what the next try from the left comes to.
			*known = stretch{start: pos, end: reached, taken: taken, closed: true, set: true}
			return reached, taken, false
		}
		reached += w
		taken++
	}
	switch {
	case reached == known.start:
		known.start, known.taken = pos, known.taken+taken
		return pos, 0, true
	case taken == most:
		return reached, taken, false
	}
	// A character went over where the stretch begins, so the stretch does not tell what follows.
	end, more := advance[M](p, one, s, reached, rest(most, taken))
	return end, taken + more, false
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

// head returns where a loop goes on from the OpLoopHead at pc, with left units of the text left, and false if the
// loop fails there.
func (m *Machine) head(p *Code, pc, left int) (int, bool) {
	inst, loop := &p.Insts[pc], &p.Insts[pc-1]
	done := m.regs[inst.Arg]
	switch {
	case left < loop.Out:
		// Avoids iterations where the text left is too short for what follows the loop.
		return pc, false
	case done < loop.Arg2:
		return inst.Out, true
	case inst.Arg2 >= 0 && done >= inst.Arg2:
		return inst.Alt, true
	}
	return pc + 1, true
}

// iterateEmpty counts an iteration of a loop that matched nothing, with left units of the text left, and reports
// false if it is not to count.
func (m *Machine) iterateEmpty(p *Code, inst *Inst, left int) bool {
	loop := &p.Insts[inst.Out-1]
	done, low := m.regs[inst.Arg], loop.Arg2
	switch {
	case inst.Arg2&EmptyFails != 0 && done >= low:
		return false
	case inst.Arg2&EmptySkips != 0 && done+1 < low:
		m.setReg(inst.Arg, low)
		return true
	case inst.Arg2&EmptyLeaps != 0:
		// Each iteration that counts past the least takes a unit, and none begins where fewer units are left than must
		// follow the loop. Below the count that those units could take to the most, what follows does not depend on
		// the count, so the iterations up to there would each match nothing again and fail where this one fails.
		// Keeps the frames of a count in the millions, which those iterations would each leave, out of the stack.
		if far := min(low-1, p.Insts[inst.Out].Arg2-(left+1-loop.Out)-1); far > done+1 {
			m.setReg(inst.Arg, far)
			return true
		}
	}
	m.setReg(inst.Arg, done+1)
	return true
}
