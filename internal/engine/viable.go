// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import "unicode/utf8"

// A search can meet more counts of a loop than it can remember the failures of. Where what follows the loop and what
// an iteration can take depend on the position alone, each position gets the counts from which the rest of the
// pattern can match, and an iteration that ends at another count is given up.

// viable holds the counts of one counted loop from which the rest of the pattern can match, at each position.
type viable struct {
	head int // Where the OpLoopHead of the loop is.
	// Where the ranges of each position end. Those of a position begin where those of the position after it end, as
	// they are found from the end of the text back.
	ends   []int32
	ranges []int32 // Pairs of a first and a last count, in order and apart.
	off    bool    // The counts were given up, as they took too much room or too long.
	// For each branch of the body, by where its OpRecord is from first on, and each of the width units that an
	// iteration can have taken from start, the round in which the branch was last taken there. Each start has a round
	// of its own.
	seen         []int
	round, start int
	first, width int
}

// at returns the ranges of pos.
func (v *viable) at(pos int) []int32 { return v.ranges[v.ends[pos+1]:v.ends[pos]] }

// has reports whether the rest of the pattern can match at pos from count.
func (v *viable) has(pos, count int) bool {
	for ranges := v.at(pos); len(ranges) > 0; ranges = ranges[2:] {
		if int(ranges[0]) <= count && count <= int(ranges[1]) {
			return true
		}
	}
	return false
}

// unseen reports whether the branch whose OpRecord is at record is taken at pos for the first time in the round. The
// ways on from it are the same each time, and so are the ends.
func (v *viable) unseen(record, pos int) bool {
	last := &v.seen[(record-v.first)*v.width+pos-v.start]
	if *last == v.round {
		return false
	}
	*last = v.round
	return true
}

// viability holds the counts that the counted loops of a search found. It is of one table of failures, and is
// emptied with it.
type viability struct {
	tables   []viable // The counts of each loop that has found them.
	recorded int      // How many failures in counted loops were recorded in the table of failures.
	// The loop whose iterations are being collected, with where they end, or nil.
	collecting *viable
	ends       []int
}

// reset forgets the counts, for a new table of failures.
func (v *viability) reset() {
	v.tables = v.tables[:0]
	v.recorded = 0
}

// viableLoop runs an OpLoopViable or an OpLoopNextViable at pc as the OpLoop or OpLoopNext that it is, and fails
// where the rest of the pattern cannot match from the count that the loop then has.
func viableLoop[M mode, T Unit](m *Machine, p *Code, inst *Inst, pc int, s []T, pos int) (int, int, bool) {
	head := pc + 1
	if inst.Op == OpLoopNextViable {
		head = inst.Out
		if collecting := m.viability.collecting; collecting != nil && collecting.head == head {
			m.viability.ends = append(m.viability.ends, pos)
			return pc, pos, false
		}
	}
	next, pos, ok := repeat[M](m, p, inst, pc, s, pos)
	if ok && !canMatch[M](m, p, s, head, pos, m.regs[inst.Arg]) {
		return pc, pos, false
	}
	return next, pos, ok
}

// canMatch tells whether the rest of the pattern can match from the OpLoopHead at head with count iterations made
// and pos reached. It finds the counts of the loop when first asked after enough failures.
func canMatch[M mode, T Unit](m *Machine, p *Code, s []T, head, pos, count int) bool {
	// A search for a given end, or for the farthest one, does not end at the first match. Finding the counts takes less
	// than recording a failure at each position, so a search that has recorded fewer goes without them.
	if m.target != anyEnd || m.viability.recorded <= m.memo.stride {
		return true
	}
	tables := m.viability.tables
	for i := range tables {
		if tables[i].head == head {
			return tables[i].off || tables[i].has(pos, count)
		}
	}
	// Finding the counts is done once, and is not what the memory enters from then on.
	entered := m.learned.trial.entered
	found := findViable[M](m, p, s, head)
	m.learned.trial.entered = entered
	m.viability.tables = append(m.viability.tables, found)
	return found.off || found.has(pos, count)
}

// findViable returns the counts of the loop of the OpLoopHead at head. It runs what follows the loop, and one
// iteration, from each position, on the frames above those of the search.
func findViable[M mode, T Unit](m *Machine, p *Code, s []T, head int) viable {
	table := viable{head: head, ends: make([]int32, len(s)+2)} //nolint:mnd // the position past the text too
	room := m.room() - len(table.ends) - table.prepare(p)
	// What follows the loop is matched again from each position, so the frames of those matches are held to the
	// backtracks that the search is allowed before it remembers failures.
	frames, allowed := 0, p.window(m.memo.stride)
	var set []int32
	for pos := len(s); pos >= 0 && room >= 0; pos-- {
		var used int
		set, used = countsAt[M](m, p, s, &table, set[:0], pos)
		table.ranges = append(table.ranges, set...)
		table.ends[pos] = int32(len(table.ranges)) //nolint:gosec // below room
		if frames += used; len(table.ranges) > room || frames > allowed {
			room = -1
		}
	}
	if room < 0 {
		return viable{head: head, off: true}
	}
	values := len(table.ends) + len(table.ranges) + len(table.seen)*wordBits/leastBits
	m.loops.sparse.room -= values * leastBits / sparseSlotBits
	return table
}

// countsAt appends to set the ranges of counts from which the rest of the pattern can match at pos, given those of
// the positions after it in table, and returns set with how many frames a match of what follows the loop left.
func countsAt[M mode, T Unit](m *Machine, p *Code, s []T, table *viable, set []int32, pos int) ([]int32, int) {
	low, high := p.Insts[table.head-1].Arg2, p.Insts[table.head].Arg2
	matched, used := follows[M](m, p, s, p.Insts[table.head].Alt, pos)
	if matched {
		set = append(set, int32(low), int32(high)) //nolint:gosec // counts are below the limit of the parser
	}
	empty := false
	for _, end := range iterationEnds[M](m, p, s, table, pos) {
		if end == pos {
			empty = true
			continue
		}
		set = appendBefore(set, table.at(end), high)
	}
	set = merged(set)
	// An iteration that takes nothing counts below the least count, so a count below one that can match there can
	// match too.
	if most := lastUpTo(set, low); empty && most > 0 {
		set = merged(append(set, 0, int32(most-1))) //nolint:gosec // below the least count
	}
	return set, used
}

// room returns how many values of 32 bits the tables of failures leave of maxMemoBits.
func (m *Machine) room() int {
	return (maxMemoBits-m.loops.rows*m.memo.stride)/leastBits - m.loops.leasts*m.memo.stride
}

// prepare makes seen, and returns how many values of 32 bits it takes.
func (v *viable) prepare(p *Code) int {
	body, next := p.Insts[v.head].Out, p.Insts[v.head].Alt-1
	last := 0
	for pc := body; pc < next; pc++ {
		if inst := &p.Insts[pc]; inst.Op == OpSplitMemo && inst.Arg2 > 0 {
			if v.first == 0 {
				v.first = inst.Arg2
			}
			last = inst.Arg2
		}
	}
	// A character takes utf8.UTFMax units at most in every encoding.
	v.width = utf8.UTFMax*p.longest(body, next) + 1
	v.seen = make([]int, (last-v.first+1)*v.width)
	return len(v.seen) * wordBits / leastBits
}

// longest returns the most characters that the instructions from pc up to end take, which have no loop among them.
func (p *Code) longest(pc, end int) int {
	const unreached = -1
	most := make([]int, end-pc+1)
	for i := range most[1:] {
		most[i+1] = unreached
	}
	reach := func(to, chars int) { most[to-pc] = max(most[to-pc], chars) }
	for from := pc; from < end; from++ {
		chars := most[from-pc]
		if chars == unreached {
			continue
		}
		switch inst := &p.Insts[from]; inst.Op { //nolint:exhaustive // the others take nothing and go on at the next one
		case OpRune, OpRuneFold, OpAny, OpClass:
			reach(from+1, chars+1)
		case OpSplit, OpSplitMemo:
			reach(inst.Out, chars)
			reach(inst.Alt, chars)
		case OpJmp, OpLook, OpNot:
			// A lookaround takes nothing, and what follows it is at Out.
			reach(inst.Out, chars)
		default:
			reach(from+1, chars)
		}
	}
	return most[end-pc]
}

// appendBefore appends to set the counts from which an iteration leads to one of the counts in ranges, which are one
// lower and below high.
func appendBefore(set, ranges []int32, high int) []int32 {
	for ; len(ranges) > 0; ranges = ranges[2:] {
		first, last := max(ranges[0]-1, 0), min(ranges[1]-1, int32(high-1)) //nolint:gosec // a count
		if first <= last {
			set = append(set, first, last)
		}
	}
	return set
}

// merged puts the ranges of set in order and joins those that meet.
func merged(set []int32) []int32 {
	for i := 2; i < len(set); i += 2 {
		for j := i; j > 0 && set[j] < set[j-2]; j -= 2 {
			set[j], set[j-2] = set[j-2], set[j]
			set[j+1], set[j-1] = set[j-1], set[j+1]
		}
	}
	kept := 0
	for i := 0; i < len(set); i += 2 {
		if kept > 0 && set[i] <= set[kept-1]+1 {
			set[kept-1] = max(set[kept-1], set[i+1])
			continue
		}
		set[kept], set[kept+1] = set[i], set[i+1]
		kept += 2
	}
	return set[:kept]
}

// lastUpTo returns the largest count in set that is no more than limit, or -1.
func lastUpTo(set []int32, limit int) int {
	last := -1
	for ; len(set) > 0; set = set[2:] {
		if int(set[0]) <= limit {
			last = max(last, min(int(set[1]), limit))
		}
	}
	return last
}

// follows reports whether the program matches from pc at pos, and how many frames the match left. It leaves the
// machine as it found it.
func follows[M mode, T Unit](m *Machine, p *Code, s []T, pc, pos int) (bool, int) {
	base := len(m.stack)
	// The run ends at the OpStop once it has failed every way.
	m.stack = append(m.stack, frame{frameBranch, m.memo.marks + 1, pos})
	m.part = int32(pc) //nolint:gosec // below the limit on instructions
	if !execute[M, uncounted](m, p, s, pos) {
		return false, 0
	}
	used := len(m.stack) - base
	m.undo(base)
	return true, used
}

// iterationEnds returns where an iteration of the loop of table can end that begins at pos. The slice is valid
// until the next call.
func iterationEnds[M mode, T Unit](m *Machine, p *Code, s []T, table *viable, pos int) []int {
	table.round++
	table.start = pos
	m.viability.ends = m.viability.ends[:0]
	m.viability.collecting = table
	m.stack = append(m.stack, frame{frameBranch, m.memo.marks + 1, pos})
	m.part = int32(p.Insts[table.head].Out) //nolint:gosec // below the limit on instructions
	execute[M, uncounted](m, p, s, pos)
	m.viability.collecting = nil
	return m.viability.ends
}
