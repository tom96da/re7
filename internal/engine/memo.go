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
	// Avoids tables of more than 128 MiB in all.
	maxMemoBits = 1 << 30
	// The list of marked words holds at most one entry for this many words of the table. Clearing the whole table costs
	// less than clearing a longer list.
	listedShare = 4
)

type memo struct {
	bits []uint64
	// Avoids eight bytes for each entry, as the index of a word fits in four.
	dirty  []int32 // The words of bits that may hold a mark, unless the list is full. The others are zero.
	stride int     // Positions of the text, one more than its length.
	marks  int     // Where the OpMark is. The OpStop follows it.
	on     bool    // Failures are being remembered.
	once   bool    // A branch is marked when it is taken, not when it fails.
	marked []int   // The marks made by the run, which a match does not leave behind.
	ready  bool    // The table holds the failures in the text being searched, which stay true for it.
	keyed  keyed   // The failures of a program with back references.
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
	// Avoids clearing at each search what only a search that ran an OpCount leaves behind.
	if m.stretching {
		clear(m.stretches)
		m.stretching = false
	}
	m.literals.ready = false
	m.learned = learned{}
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
		// Avoids the table for a program that tries each of its branches about once at each position. Avoids a call here,
		// and so a start of a search that is not inlined.
		m.budget = (backtracksPerUnit+p.Branches)*(units-pos) + backtracksBase
		m.learned.trial.from = pos
	}
}

// window returns how many backtracks a search of a text of units makes at most if it tries each branch of the
// pattern about once at each position. A repetition written out has a copy of a branch at each of the positions.
func (p *Code) window(units int) int {
	return (backtracksPerUnit+p.Branches)*max(units, 0) + backtracksBase
}

// The memory of failures is kept while it pays. Without it a search makes a backtrack for each branch that it enters,
// so its last runs tell what a run costs. What a run with it enters above its share comes from a reserve, and an empty
// reserve gives the memory up for an allowance that doubles.

// keepShare is how many times fewer branches the memory must enter, in halves, and keepShareKeyed the same where a
// failure is kept with what groups hold. Entering a branch with the memory took 1.33 to 1.64 times as long as a
// backtrack without it, and 4.8 to 9.9 times as long where the pattern has a back reference. Each is the middle of
// its range, where keeping the memory wrongly and giving it up wrongly cost about the same.
const (
	keepShare      = 3
	keepShareKeyed = 14
	halves         = 2
)

// copyBacktracks is how many backtracks a search makes for each instruction of the program before the copy that
// remembers is made, and copyBacktracksKeyed the same where the pattern has a back reference. Making the copy took as
// long as 0.3 to 0.6 backtracks for each instruction, and 9 to 15 with a back reference.
const (
	copyBacktracks      = 1
	copyBacktracksKeyed = 16
)

// recentShift sets how many of the last runs tell what a run costs without the memory.
const recentShift = 3

type trial struct {
	entered int // Branches that the runs entered since one was last judged.
	doubled int // How many times the memory was given up in the text. The allowance doubles from the second time on.
	// Where the search began, or negative once the allowance has had its doublings.
	from int
	// The run that last used up an allowance, and the backtracks that went into it.
	stuck, sunk int
	paid        bool // The search has made the backtracks that making the copy of the program takes.
	rate        int  // Branches that the memory may enter for each run.
	reserve     int  // Branches that the memory may still enter above that.
	room        int  // The most that the reserve holds.
	first       bool // No run has ended since the memory began, and the first one fills the table.
	// How many failures in counted loops were recorded when a run was last judged.
	recorded int
}

// grant gives a search that goes without the memory again what is left of its allowance, when a run at start has
// used up what it had, and reports false if nothing is left.
func (m *Machine) grant(p *Code, start, units int) bool {
	t := &m.learned.trial
	// The backtracks of a run that the allowance ends in again and again add up.
	if t.stuck != start {
		t.stuck, t.sunk = start, 0
	}
	t.sunk += m.learned.oracle.last
	// Avoids making the copy of the program that remembers for a search that takes less than making it does.
	if !t.paid && p.memoized.Load() == nil {
		t.paid = true
		m.budget = len(p.Insts) * copyBacktracks
		if p.Keyed {
			m.budget = len(p.Insts) * copyBacktracksKeyed
		}
		return true
	}
	// A new search had one window, which every search begins with.
	if t.doubled <= 1 || t.from < 0 {
		return false
	}
	window := p.window(units - t.from)
	t.from = ^t.from
	m.budget = window<<(t.doubled-1) - window
	return true
}

// open begins the judging of the memory, which a run at start begins with.
func (m *Machine) open(p *Code, start, units int) {
	t, runs := &m.learned.trial, &m.learned.oracle
	each := runs.recent >> recentShift
	// The average of a few runs is of them all.
	if runs.tries < 1<<recentShift {
		each = runs.backtracks / max(runs.tries, 1)
	}
	// A run that a whole window does not get through costs what went into it, which tells more than the runs before it.
	if t.sunk >= p.window(units-start) {
		each = t.sunk
	}
	share := keepShare
	if p.Keyed {
		share = keepShareKeyed
	}
	t.rate = halves * each / share
	t.entered, t.room, t.first = 0, 0, true
	t.recorded = m.viability.recorded
}

// judge gives the memory up after a run at start that failed, if it does not pay. A run that matched is judged
// with the next one that fails.
func (m *Machine) judge(p *Code, start, units int) {
	t := &m.learned.trial
	entered := t.entered
	t.entered = 0
	t.room = max(t.room, entered)
	// The first run fills the table. A counted loop finds the counts that can match only once the search has recorded
	// as many failures in counted loops as the text has positions, so a search that records them is judged after that.
	recorded := t.recorded
	t.recorded = m.viability.recorded
	if t.first || t.recorded > 0 && recorded <= m.memo.stride {
		t.reserve, t.first = t.room, false
		return
	}
	if t.reserve = min(t.reserve+t.rate, t.room) - entered; t.reserve >= 0 {
		return
	}
	// The first time, the search gets as much again as it had before the memory.
	m.budget = p.window(units-start-1) << t.doubled
	t.doubled++
	t.from = ^start
	m.memo.on = false
}

func (m *Machine) spent() bool {
	m.budget--
	return m.budget < 0
}

func (m *Machine) remember(p *Code, units int) bool {
	stride := units + 1
	rows, leasts, fits := p.dense(stride)
	if !p.Memoizable || !p.Keyed && !fits || p.Keyed && units > math.MaxInt32 {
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
		m.memo.bits, m.memo.dirty = wiped(m.memo.bits, m.memo.dirty, (rows*stride+wordBits-1)/wordBits)
		m.loops.reset(rows, leasts, stride)
		m.viability.reset()
		m.memo.ready = true
	}
	m.memo.stride = stride
	m.memo.marks = len(p.Insts)
	m.memo.once = p.VisitOnce
	m.memo.on = true
	m.budget = math.MaxInt
	return true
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
		Branches: p.Branches, VisitOnce: p.VisitOnce, Keyed: p.Keyed, Rows: p.Rows, PlainRows: p.PlainRows,
		Least: p.Least,
	}
	p.memoized.CompareAndSwap(nil, copied)
	return p.memoized.Load()
}

// memoInsts returns the copy of the program that remembers failures.
func (p *Code) memoInsts() []Inst {
	// An OpMark and an OpStop follow the program.
	insts := append(slices.Clone(p.Insts), Inst{Op: OpMark}, Inst{Op: OpStop})
	for pc := range p.Insts {
		switch inst := &insts[pc]; inst.Op { //nolint:exhaustive // only these differ in the copy
		case OpSplit:
			inst.Op = OpSplitMemo
			if inst.Arg2 > 0 {
				// A branch in a counted loop has an OpRecord with its OpLevel instructions after those, which its Arg2
				// points to.
				record := len(insts)
				insts = p.appendRecord(insts, pc)
				insts[pc].Arg2 = record
			}
		case OpLoop:
			if inst.Alt != 0 {
				inst.Op = OpLoopViable
				// The OpLoopNext of the loop is the last instruction of its body.
				insts[insts[pc+1].Alt-1].Op = OpLoopNextViable
			}
		}
	}
	return insts
}

// enter is for a branch at pos. It reports false if that has failed before, and otherwise leaves a frame that
// records the failure when backtracking comes back through it.
func (m *Machine) enter(p *Code, inst *Inst, pos int) bool {
	m.learned.trial.entered++
	// Avoids the work of a counted loop for the branches outside every counted loop, which are most.
	if inst.Arg2 != 0 {
		return inst.Arg2 == Unremembered || m.enterLoop(p, inst, pos)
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

// begun returns how many of the iterations around branch that an OpLoopMark begins began at pos. Each of them fails
// where it ends unless it takes a character, so a failure at pos holds only for the same number.
func (m *Machine) begun(p *Code, branch *Inst, pos int) int {
	n := 0
	for at := branch.Within; at > 0; at = p.Insts[at].Within {
		around := &p.Insts[at]
		// A counted loop around the branch has its count in the row instead.
		if around.Op != OpLoopMark {
			continue
		}
		// An iteration begins within the one around it, so no iteration further out began at pos either.
		if m.regs[around.Arg] != pos {
			break
		}
		n++
	}
	return n
}

// wiped returns a table emptied and with n cells, and the emptied list of its cells that may be set. The cells that
// are not in the list are zero, unless the list is full.
func wiped[E any](cells []E, set []int32, n int) ([]E, []int32) {
	// Avoids clearing the whole table, as a search can empty it at each start after using little of it.
	if len(set) < len(cells)/listedShare {
		var zero E
		for _, at := range set {
			cells[at] = zero
		}
	} else {
		clear(cells)
	}
	return resized(cells, n), set[:0]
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
