// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"math"
	"slices"
	"unsafe"
)

// A search that backtracks past its allowance starts again on a copy of the program. The branches of the copy skip
// the positions where they have failed. A branch in a lookbehind is left out, as it reads leftward. A failure in a
// loop is kept with the counts of the counted loops around it and with how many of the iterations around it began at
// the position, which decide what follows. A pattern with a back reference keys a failure also by what its groups
// hold.

const (
	// Avoids the table for a pattern that is fast, which stays below this many backtracks.
	backtracksPerUnit = 4
	backtracksBase    = 256
	// Avoids a table of more than 128 MiB, so that a search that needs more goes on without one.
	maxMemoBits = 1 << 30
	// The bits of an entry of least counts.
	leastBits = 32
	// The list of marked words holds at most one entry for this many words of the table. Clearing the whole table costs
	// less than clearing a longer list.
	listedShare = 4
)

type memo struct {
	bits []uint64
	// Avoids eight bytes for each entry, as the index of a word fits in four.
	dirty []int32 // The words of bits that may hold a mark, unless the list is full. The others are zero.
	// For each row of least counts and each position, one more than the least count that has failed there, or 0.
	least   []int32
	lowered []int32 // The entries of least that may be set, unless the list is full. The others are zero.
	stride  int     // Positions of the text, one more than its length.
	rows    int     // The rows of bits that the table holds. The failures of the rows after them are in sparse.
	leasts  int     // The rows of least counts that the table holds, likewise.
	marks   int     // Where the OpMark is.
	on      bool    // Failures are being remembered.
	once    bool    // A branch is marked when it is taken, not when it fails.
	marked  []int   // The marks made by the run, which a match does not leave behind.
	ready   bool    // The table holds the failures in the text being searched, which stay true for it.
	sparse  sparse
	keyed   keyed // The failures of a program with back references.
}

// Types, not values, to keep a branch on counting out of the code made for one.
type budgeting interface {
	counted | uncounted
}

type (
	counted   bool
	uncounted struct{}
)

func counts[B budgeting]() bool {
	var zero B
	return unsafe.Sizeof(zero) != 0
}

func (m *Machine) begin(p *Code, units int) {
	clear(m.runs)
	m.literals.ready = false
	m.oracle = oracle{}
	// A table is of one text, and a search of a program that does not count its backtracks can still make one.
	m.memo.on, m.memo.ready = false, false
	// Avoids the multiplication for a search that does not look for the longest match.
	if m.longest {
		m.allowance = (backtracksPerUnit+p.Splits)*units + backtracksBase
	}
	// Avoids the allowance for a program whose backtracks are not counted.
	if p.Counted {
		m.rearm(p, 0, units)
	}
}

func (m *Machine) rearm(p *Code, pos, units int) {
	if p.Counted && !m.memo.on {
		// Avoids the table for a program that tries each of its branches about once at each position.
		m.budget = (backtracksPerUnit+p.Splits)*(units-pos) + backtracksBase
	}
}

func (m *Machine) spent() bool {
	m.budget--
	return m.budget < 0
}

func (m *Machine) remember(p *Code, units int) bool {
	stride := units + 1
	rows, leasts, fits := p.dense(stride)
	if !p.Memoizable || !p.Keyed && !fits || p.Keyed && (units > math.MaxInt32 || p.Rows > maxKeyedRows) {
		m.budget = math.MaxInt
		return false
	}
	// Avoids clearing a table that already holds failures in the text, which a capture may use again and again.
	if p.Keyed {
		if !m.memo.ready {
			m.memo.keyed.reset()
			m.memo.ready = true
		}
	} else if !m.memo.ready {
		m.memo.wipe((rows*stride+wordBits-1)/wordBits, leasts*stride)
		m.memo.sparse.reset((maxMemoBits - rows*stride - leastBits*leasts*stride) / sparseSlotBits)
		m.memo.ready = true
	}
	m.memo.stride, m.memo.rows, m.memo.leasts = stride, rows, leasts
	m.memo.marks = len(p.Insts)
	m.memo.once = p.VisitOnce
	m.memo.on = true
	m.budget = math.MaxInt
	return true
}

// dense returns how many rows of bits and of least counts the table of p holds for a text of stride positions, and
// false if it holds none. Where the rows of the counted loops would take the table past maxMemoBits, it holds only
// the rows of the branches outside them, so that a count does not cost those branches their table.
func (p *Code) dense(stride int) (int, int, bool) {
	if all := int64(p.Rows) + leastBits*int64(p.Least); all == 0 || int64(stride) <= maxMemoBits/all {
		return int(p.Rows), int(p.Least), true
	}
	if p.PlainRows == 0 || int64(stride) <= maxMemoBits/int64(p.PlainRows) {
		return int(p.PlainRows), 0, true
	}
	return 0, 0, false
}

// remembering returns the program that remembers the failures of its branches, which is made once.
func (p *Code) remembering() *Code {
	if known := p.memoized.Load(); known != nil {
		return known
	}
	var insts []Inst
	if p.Keyed {
		insts = p.keyedInsts()
	} else {
		insts = p.memoInsts()
	}
	// Avoids copying the pointers that make the program safe for concurrent use.
	copied := &Code{
		Insts: insts, Sets: p.Sets, NumGroups: p.NumGroups, Names: p.Names, Canonicalize: p.Canonicalize,
		NumRegs: p.NumRegs, CodeUnits: p.CodeUnits, EmptyAfterMatch: p.EmptyAfterMatch, Splits: p.Splits,
		VisitOnce: p.VisitOnce, Keyed: p.Keyed, Rows: p.Rows, PlainRows: p.PlainRows, Least: p.Least,
	}
	p.memoized.CompareAndSwap(nil, copied)
	return p.memoized.Load()
}

// memoInsts returns the instructions of the copy that remembers failures. An OpMark follows the program, and then an
// OpRecord for each branch in a counted loop, which the Arg2 of the branch then points to.
func (p *Code) memoInsts() []Inst {
	insts := append(slices.Clone(p.Insts), Inst{Op: OpMark})
	for pc := range p.Insts {
		if insts[pc].Op != OpSplit {
			continue
		}
		insts[pc].Op = OpSplitMemo
		if kind := insts[pc].Arg2; kind > 0 {
			insts[pc].Arg2 = len(insts)
			insts = append(insts, p.recordOf(pc, kind))
		}
	}
	return insts
}

// noMark is the Alt of an OpRecord whose branch is right in the iteration of its counted loop.
const noMark = -1

// recordOf returns the OpRecord of the branch at pc, which is in a counted loop. Out is where the OpLoopHead of the
// innermost such loop is. Where that loop is in no other and the branch is in no other iteration of its body than
// one that an OpLoopMark begins, Rune is set and Alt is the register of the OpLoopMark, or noMark.
func (p *Code) recordOf(pc, kind int) Inst {
	record := Inst{Op: OpRecord, Arg: pc, Arg2: kind, Alt: noMark}
	around := p.Insts[pc].Within
	if p.Insts[around].Op == OpLoopMark && p.Insts[p.Insts[around].Within].Op == OpLoopHead {
		record.Alt = p.Insts[around].Arg
		around = p.Insts[around].Within
	}
	if p.Insts[around].Op == OpLoopHead && p.Insts[around].Within == 0 {
		record.Rune = 1
	}
	for p.Insts[around].Op != OpLoopHead {
		around = p.Insts[around].Within
	}
	record.Out = int(around)
	return record
}

// enter is for a branch at pos. It reports false if that has failed before, and otherwise leaves a frame that
// records the failure when backtracking comes back through it.
func (m *Machine) enter(p *Code, inst *Inst, pos int) bool {
	// Keeps the branches outside every counted loop, which are most, clear of what a count needs.
	if inst.Arg2 != 0 {
		return inst.Arg2 == Unremembered || m.enterCounted(p, inst, pos)
	}
	row := inst.Arg
	// Avoids a call for a branch outside every loop.
	if inst.Within > 0 {
		row += m.begun(p, inst, pos)
	}
	cell := row*m.memo.stride + pos
	if m.memo.bits[cell/wordBits]&(1<<(cell%wordBits)) != 0 {
		// With once set, a way back to the branch at the position ends here too.
		return false
	}
	if m.memo.once {
		m.memo.mark(cell)
		m.memo.marked = append(m.memo.marked, cell)
		return true
	}
	// Avoids a kind of frame for a failure, which would keep backtracking from being inlined.
	m.stack = append(m.stack, frame{frameBranch, m.memo.marks, cell})
	return true
}

// begun returns how many of the iterations around a branch outside every counted loop began at pos. An iteration
// begins within the one around it, so those are the innermost ones. One that began at pos fails where it ends unless
// it takes a character, so a failure at pos holds only for the same number.
func (m *Machine) begun(p *Code, branch *Inst, pos int) int {
	n := 0
	for mark := branch.Within; mark > 0 && m.regs[p.Insts[mark].Arg] == pos; mark = p.Insts[mark].Within {
		n++
	}
	return n
}

// enterCounted is enter for a branch in a counted loop, whose Arg2 is where its OpRecord is.
func (m *Machine) enterCounted(p *Code, inst *Inst, pos int) bool {
	record := &p.Insts[inst.Arg2]
	row, count := m.row(p, record, inst, pos)
	if record.Arg2 == Monotone {
		if least := m.memo.leastAt(row, pos); least != 0 && count >= int(least)-1 {
			return false
		}
	} else if m.memo.failedAt(row, pos) {
		return false
	}
	// Backtracking to the frame restores the registers, which tell the OpRecord the row again.
	m.stack = append(m.stack, frame{frameBranch, inst.Arg2, pos})
	return true
}

// record remembers that the branch of the OpRecord inst has failed at pos.
func (m *Machine) record(p *Code, inst *Inst, pos int) {
	row, count := m.row(p, inst, &p.Insts[inst.Arg], pos)
	table := &m.memo
	switch {
	case inst.Arg2 != Monotone && row < table.rows:
		table.mark(row*table.stride + pos)
	case inst.Arg2 != Monotone:
		table.sparse.set(table.key(row, pos), 1)
	case row < table.leasts:
		table.lower(row*table.stride+pos, m.widened(p, inst.Out, count, pos))
	default:
		table.sparse.lower(table.key(row, pos)|1, m.widened(p, inst.Out, count, pos))
	}
}

// widened returns the least count that a failure at count in the loop of head, with pos reached, holds from. The
// count takes part in what follows only where it is compared with the least and the most of the loop. Each
// iteration that counts past the least takes a unit, and none begins where fewer units are left than must follow
// the loop. So where the units left cannot take the count to the most, only its side of the least matters.
func (m *Machine) widened(p *Code, head, count, pos int) int {
	loop := &p.Insts[head-1]
	if count+m.memo.stride-pos-loop.Out >= p.Insts[head].Arg2 {
		return count
	}
	if count < loop.Arg2 {
		return 0
	}
	return loop.Arg2
}

func (table *memo) failedAt(row, pos int) bool {
	if row < table.rows {
		cell := row*table.stride + pos
		return table.bits[cell/wordBits]&(1<<(cell%wordBits)) != 0
	}
	return table.sparse.get(table.key(row, pos)) != 0
}

// leastAt returns one more than the least count that has failed in row at pos, or 0.
func (table *memo) leastAt(row, pos int) int32 {
	if row < table.leasts {
		return table.least[row*table.stride+pos]
	}
	return table.sparse.get(table.key(row, pos) | 1)
}

// key returns what the failures of a row of bits at pos have in sparse. The same with the lowest bit set is the key
// of a row of least counts.
func (table *memo) key(row, pos int) uint64 {
	return (uint64(row)*uint64(table.stride) + uint64(pos)) << 1 //nolint:gosec // neither is negative
}

// row returns the row of the table that keeps the failures at pos of a branch in a counted loop, whose OpRecord is
// record. For a Monotone branch it also returns the count of the innermost counted loop around the branch, which the
// row keeps the least of instead.
func (m *Machine) row(p *Code, record, branch *Inst, pos int) (int, int) {
	// Avoids going through the iterations around the branch where there is one counted loop, as in most patterns.
	if record.Rune != 0 && record.Arg2 == Monotone {
		row := branch.Arg
		if record.Alt != noMark && m.regs[record.Alt] == pos {
			row++
		}
		return row, m.regs[p.Insts[record.Out].Arg]
	}
	return m.rowAround(p, branch, pos, record.Arg2 == Monotone)
}

// rowAround is row for a branch with any iterations around it, of which least tells whether it is Monotone.
func (m *Machine) rowAround(p *Code, branch *Inst, pos int, least bool) (int, int) {
	digits, iterations, begun, count := 0, 0, 0, 0
	for at := branch.Within; at > 0; at = p.Insts[at].Within {
		around := &p.Insts[at]
		reg := m.regs[around.Arg]
		switch {
		case around.Op == OpLoopMark:
			// An iteration begins within the one around it, so only the innermost ones can have begun at pos. One that
			// began there fails where it ends unless it takes a character.
			if begun == iterations && reg == pos {
				begun++
			}
			iterations++
		case least:
			count, least = reg, false
		default:
			digits = digits*around.Arg2 + reg
		}
	}
	return branch.Arg + digits*(iterations+1) + begun, count
}

// MaxRows bounds the rows of each kind in a program whose failures are remembered.
const MaxRows = math.MaxInt32

// RowsOf returns how many rows the failures of a branch take in the table, and no more than MaxRows.
func (p *Code) RowsOf(branch *Inst) int {
	rows, iterations, least := 1, 0, branch.Arg2 == Monotone
	for at := branch.Within; at > 0; at = p.Insts[at].Within {
		around := &p.Insts[at]
		switch {
		case around.Op == OpLoopMark:
			iterations++
		case least:
			least = false
		default:
			// A counted loop goes on from each of its counts below the most in its own way.
			rows = rowProduct(rows, around.Arg2)
		}
	}
	return rowProduct(rows, iterations+1)
}

func rowProduct(a, b int) int {
	if b > 0 && a > MaxRows/b {
		return MaxRows
	}
	return a * b
}

func (table *memo) wipe(words, entries int) {
	// Avoids clearing the whole table, as a search can empty it at each start after using little of it.
	if len(table.dirty) < table.listed() {
		for _, word := range table.dirty {
			table.bits[word] = 0
		}
	} else {
		clear(table.bits)
	}
	table.dirty = table.dirty[:0]
	table.bits = resized(table.bits, words)
	if len(table.lowered) < len(table.least)/listedShare {
		for _, at := range table.lowered {
			table.least[at] = 0
		}
	} else {
		clear(table.least)
	}
	table.lowered = table.lowered[:0]
	table.least = resized(table.least, entries)
}

// resized returns s with n elements, which are zero where s had none.
func resized[E any](s []E, n int) []E {
	if cap(s) < n {
		return make([]E, n)
	}
	return s[:n]
}

func (table *memo) listed() int { return len(table.bits) / listedShare }

func (table *memo) mark(bit int) {
	word := bit / wordBits
	// Avoids a list that grows without end, as a word emptied by a match is listed again when it is marked again.
	if table.bits[word] == 0 && len(table.dirty) < table.listed() {
		table.dirty = append(table.dirty, int32(word)) //nolint:gosec // below maxMemoBits
	}
	table.bits[word] |= 1 << (bit % wordBits)
}

// lower records at entry at that a failure holds from count on.
func (table *memo) lower(at, count int) {
	least := &table.least[at]
	// A run at a smaller count can have failed there since the branch was entered.
	if *least != 0 && int(*least) <= count+1 {
		return
	}
	if *least == 0 && len(table.lowered) < len(table.least)/listedShare {
		table.lowered = append(table.lowered, int32(at)) //nolint:gosec // below maxMemoBits
	}
	*least = int32(count + 1) //nolint:gosec // counts are below the limit of the parser
}

// forget clears the marks of a run that matched. A mark on the way that matched is no failure, and a search from
// another position could take that way.
func (m *Machine) forget() {
	for _, bit := range m.memo.marked {
		m.memo.bits[bit/wordBits] &^= 1 << (bit % wordBits)
	}
	m.memo.marked = m.memo.marked[:0]
}

func (m *Machine) unwind() {
	for _, fr := range slices.Backward(m.stack) {
		switch fr.kind {
		case frameCap:
			m.caps[fr.a] = fr.b
		case frameReg:
			m.regs[fr.a] = fr.b
		case frameBranch:
		}
	}
	m.stack = m.stack[:0]
}
