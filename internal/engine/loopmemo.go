// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import "math"

// What follows a branch in a counted loop depends on the counts of the loops around it, so its failures are kept in a
// row for each of those counts, and a Monotone branch keeps the least failed count of the innermost loop instead. The
// rows that do not fit the tables are kept by key, so that a search pays for the counts that it meets and not for
// those that the pattern allows.

// leastBits is the bits of an entry of least counts.
const leastBits = 32

// MaxRows bounds the rows of each kind in a program whose failures are remembered, which a keyed entry holds in 32
// bits.
const MaxRows = math.MaxInt32

// loopMemo holds the failures of the branches in counted loops that the table of bits does not.
type loopMemo struct {
	// For each row of least counts and each position, one more than the least count that has failed there, or 0.
	least   []int32
	lowered []int32 // The entries of least that may be set, unless the list is full. The others are zero.
	rows    int     // The rows that the table of bits holds.
	leasts  int     // The rows that least holds.
	sparse  sparse  // The failures of the rows after those that the two tables hold.
}

// reset empties the failures for a table of bits of rows rows, with leasts rows of least counts, of a text of stride
// positions.
func (l *loopMemo) reset(rows, leasts, stride int) {
	l.least, l.lowered = wiped(l.least, l.lowered, leasts*stride)
	l.rows, l.leasts = rows, leasts
	l.sparse.reset((maxMemoBits - rows*stride - leastBits*leasts*stride) / sparseSlotBits)
}

// lower records at entry at of least that a failure holds from count on.
func (l *loopMemo) lower(at, count int) {
	least := &l.least[at]
	// A run at a smaller count can have failed there since the branch was entered.
	if *least != 0 && int(*least) <= count+1 {
		return
	}
	if *least == 0 && len(l.lowered) < len(l.least)/listedShare {
		l.lowered = append(l.lowered, int32(at)) //nolint:gosec // below maxMemoBits
	}
	*least = int32(count + 1) //nolint:gosec // counts are below the limit of the parser
}

// dense returns how many rows of bits and of least counts the tables of p hold for a text of stride positions, and
// false if they hold none.
func (p *Code) dense(stride int) (int, int, bool) {
	if all := int64(p.Rows) + leastBits*int64(p.Least); all == 0 || int64(stride) <= maxMemoBits/all {
		return int(p.Rows), int(p.Least), true
	}
	// A count too large for the tables does not cost the branches outside every counted loop their table.
	if p.PlainRows == 0 || int64(stride) <= maxMemoBits/int64(p.PlainRows) {
		return int(p.PlainRows), 0, true
	}
	return 0, 0, false
}

// levels returns the OpLevel of each counted loop around branch that its row depends on, innermost first, and how many
// rows the branch takes, or false if they pass MaxRows.
func (p *Code) levels(branch *Inst, monotone bool) ([]Inst, int, bool) {
	var levels []Inst
	marks := 0
	for at := branch.Within; at > 0; at = p.Insts[at].Within {
		around := &p.Insts[at]
		switch {
		case around.Op == OpLoopMark:
			marks++
		case monotone:
			// The row keeps the least count of the innermost counted loop, so that loop has no level.
			monotone = false
		default:
			// A counted loop goes on from each of its counts below the most in its own way.
			levels = append(levels, Inst{Op: OpLevel, Arg: around.Arg, Arg2: around.Arg2})
		}
	}
	// A row for each number of the iterations around the branch that can have begun at the position.
	rows := marks + 1
	for i := len(levels) - 1; i >= 0; i-- {
		counts := levels[i].Arg2
		if rows > MaxRows/counts {
			return nil, 0, false
		}
		levels[i].Arg2, rows = rows, rows*counts
	}
	return levels, rows, true
}

// RowsOf returns how many rows the failures of a branch take, and false if they are more than MaxRows.
func (p *Code) RowsOf(branch *Inst) (int, bool) {
	_, rows, ok := p.levels(branch, branch.Arg2 == Monotone)
	return rows, ok
}

// appendRecord appends to insts the OpRecord of the branch at pc in a counted loop, and the OpLevel instructions that
// follow it.
func (p *Code) appendRecord(insts []Inst, pc int) []Inst {
	branch := &p.Insts[pc]
	levels, _, _ := p.levels(branch, branch.Arg2 == Monotone)
	head := branch.Within
	for p.Insts[head].Op != OpLoopHead {
		head = p.Insts[head].Within
	}
	insts = append(insts, Inst{Op: OpRecord, Arg: pc, Arg2: branch.Arg2, Out: int(head), Alt: len(levels)})
	return append(insts, levels...)
}

// row returns the row that keeps the failures at pos of a branch with the counted loops of levels around it.
func (m *Machine) row(p *Code, branch *Inst, levels []Inst, pos int) int {
	row := branch.Arg + m.begun(p, branch, pos)
	for i := range levels {
		row += m.regs[levels[i].Arg] * levels[i].Arg2
	}
	return row
}

// enterLoop reports whether the branch inst in a counted loop has not failed before at pos with the counts that the
// loops around it have. If so, it leaves a frame that records the failure when backtracking comes back through it.
func (m *Machine) enterLoop(p *Code, inst *Inst, pos int) bool {
	if collecting := m.viability.collecting; collecting != nil {
		// What an iteration can take does not depend on the count, which the failures here are kept by.
		return collecting.unseen(inst.Arg2, pos)
	}
	record := &p.Insts[inst.Arg2]
	row := m.row(p, inst, p.Insts[inst.Arg2+1:inst.Arg2+1+record.Alt], pos)
	if record.Arg2 == Monotone {
		count := m.regs[p.Insts[record.Out].Arg]
		if least := m.leastAt(row, pos); least != 0 && count >= int(least)-1 {
			return false
		}
	} else if m.failedAt(row, pos) {
		return false
	}
	// Backtracking to the frame restores the registers, which tell the OpRecord the row again.
	m.stack = append(m.stack, frame{frameBranch, inst.Arg2, pos})
	return true
}

// record remembers that the branch of the OpRecord at pc has failed at pos.
func (m *Machine) record(p *Code, pc, pos int) {
	inst := &p.Insts[pc]
	row := m.row(p, &p.Insts[inst.Arg], p.Insts[pc+1:pc+1+inst.Alt], pos)
	loops := &m.loops
	m.viability.recorded++
	switch {
	case inst.Arg2 != Monotone && row < loops.rows:
		m.memo.mark(row*m.memo.stride + pos)
	case inst.Arg2 != Monotone:
		loops.sparse.set(m.key(row, pos), 1)
	case row < loops.leasts:
		loops.lower(row*m.memo.stride+pos, m.widened(p, inst.Out, pos))
	default:
		loops.sparse.lower(m.key(row, pos)|1, m.widened(p, inst.Out, pos))
	}
}

// widened returns the least count from which a failure at pos holds in the loop of the OpLoopHead at head.
func (m *Machine) widened(p *Code, head, pos int) int {
	loop := &p.Insts[head-1]
	count := m.regs[loop.Arg]
	// The units to the right tell nothing about a body read leftward.
	if loop.Out == Leftward {
		return count
	}
	// Each iteration past the least count takes a unit, so where the units left cannot take the count to the most, only
	// its side of the least count tells what follows.
	if count+m.memo.stride-pos-loop.Out >= p.Insts[head].Arg2 {
		return count
	}
	if count < loop.Arg2 {
		return 0
	}
	return loop.Arg2
}

// failedAt reports whether a failure is remembered in a row of bits at pos.
func (m *Machine) failedAt(row, pos int) bool {
	if row < m.loops.rows {
		cell := row*m.memo.stride + pos
		return m.memo.bits[cell/wordBits]&(1<<(cell%wordBits)) != 0
	}
	return m.loops.sparse.get(m.key(row, pos)) != 0
}

// leastAt returns one more than the least count that has failed in a row of least counts at pos, or 0.
func (m *Machine) leastAt(row, pos int) int32 {
	if row < m.loops.leasts {
		return m.loops.least[row*m.memo.stride+pos]
	}
	return m.loops.sparse.get(m.key(row, pos) | 1)
}

// key returns what the failures of a row of bits at pos have in the sparse table. The same with the lowest bit set
// is the key of a row of least counts.
func (m *Machine) key(row, pos int) uint64 {
	return (uint64(row)*uint64(m.memo.stride) + uint64(pos)) << 1 //nolint:gosec // neither is negative
}
