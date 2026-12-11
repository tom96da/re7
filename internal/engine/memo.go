// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"math"
	"slices"
	"unsafe"
)

// A search that backtracks past its allowance starts again on a copy of the program. The branches of the copy skip
// the positions where they have failed. Some branches are left out, as a lookbehind reads leftward and a loop
// register can decide a result. A pattern with a back reference keys a failure also by what its groups hold.

const (
	// Avoids the table for a pattern that is fast, which stays below this many backtracks.
	backtracksPerUnit = 4
	backtracksBase    = 256
	// Avoids a table of more than 128 MiB, so that a search that needs more goes on without one.
	maxMemoBits = 1 << 30
)

type memo struct {
	bits   []uint64
	stride int   // Positions of the text, one more than its length.
	marks  int   // Where the instructions that remember a failure begin, one for each branch.
	on     bool  // Failures are being remembered.
	once   bool  // A branch is marked when it is taken, not when it fails.
	marked []int // The marks made by the run, which a match does not leave behind.
	ready  bool  // The table holds the failures in the text being searched, which stay true for it.
	keyed  keyed // The failures of a program with back references.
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
	m.literals.ready = false
	m.oracle = oracle{}
	// A table is of one text, and a search of a program that does not count its backtracks can still make one.
	m.memo.on, m.memo.ready = false, false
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
	words := (p.Splits*(units+1) + wordBits - 1) / wordBits
	if !p.Memoizable || !p.Keyed && words > maxMemoBits/wordBits || p.Keyed && units > math.MaxInt32 {
		m.budget = math.MaxInt
		return false
	}
	// Avoids clearing a table that already holds failures in the text, which a capture may use again and again.
	if p.Keyed {
		if !m.memo.ready {
			m.memo.keyed.reset()
			m.memo.keyed.marks = len(p.Insts)
			m.memo.ready = true
		}
	} else if !m.memo.ready {
		if cap(m.memo.bits) < words {
			m.memo.bits = make([]uint64, words)
		}
		m.memo.bits = m.memo.bits[:words]
		// Avoids clearing a table that a search does not use, as one that stays below the allowance never does.
		clear(m.memo.bits)
		m.memo.ready = true
	}
	m.memo.stride = units + 1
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
		insts = slices.Clone(p.Insts)
		for i := range insts {
			if insts[i].Op == OpSplit {
				insts[i].Op = OpSplitMemo
			}
		}
		for ordinal := range p.Splits {
			insts = append(insts, Inst{Op: OpMark, Arg: ordinal})
		}
	}
	// Avoids copying the pointers that make the program safe for concurrent use.
	copied := &Code{
		Insts: insts, Sets: p.Sets, NumGroups: p.NumGroups, Names: p.Names, Canonicalize: p.Canonicalize,
		NumRegs: p.NumRegs, CodeUnits: p.CodeUnits, EmptyAfterMatch: p.EmptyAfterMatch, Splits: p.Splits,
		VisitOnce: p.VisitOnce, Keyed: p.Keyed,
	}
	p.memoized.CompareAndSwap(nil, copied)
	return p.memoized.Load()
}

// enter is for a branch at pos. It reports false if that has failed before, and otherwise leaves a frame that
// records the failure when backtracking comes back through it.
func (m *Machine) enter(inst *Inst, pos int) bool {
	if inst.Arg2 == Unremembered {
		return true
	}
	bit := inst.Arg*m.memo.stride + pos
	if m.memo.once {
		// A way back to the branch at the position, or a way that has failed from it, ends here.
		if m.memo.bits[bit/wordBits]&(1<<(bit%wordBits)) != 0 {
			return false
		}
		m.memo.bits[bit/wordBits] |= 1 << (bit % wordBits)
		m.memo.marked = append(m.memo.marked, bit)
		return true
	}
	// Avoids a state that the table cannot tell apart, as a loop register at the position decides what follows.
	for i, r := range m.regs {
		if r == pos && i != inst.Arg2-1 {
			return true
		}
	}
	if m.memo.bits[bit/wordBits]&(1<<(bit%wordBits)) != 0 {
		return false
	}
	m.stack = append(m.stack, frame{frameBranch, m.memo.marks + inst.Arg, pos})
	return true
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
