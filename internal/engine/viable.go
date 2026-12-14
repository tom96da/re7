// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

// A failure in a counted loop is kept by its count, and a body that can take one text in many ways meets a count at
// many positions, so that a search can meet more counts than it can remember or finish. Where what follows the loop
// and what an iteration can take depend on the position alone, the loop is not gone through count by count. From
// the end of the text back, each position gets the counts from which the rest of the pattern can match, as ranges.
// A position has them from the positions where an iteration from it can end, each count one lower. An iteration is
// then given up where it ends at a count that is not among them, so the search leaves no way open that fails.

// viable holds the counts of one counted loop from which the rest of the pattern can match, at each position.
type viable struct {
	head int // Where the OpLoopHead of the loop is.
	// The ranges of a position are those from ends of the position after it up to its own ends, and the position past
	// the text has none. They are found from the end of the text back.
	ends   []int32
	ranges []int32 // Pairs of a first and a last count, in order and apart.
	off    bool    // The counts were given up, as they took too much room or too long.
}

func (v *viable) at(pos int) []int32 { return v.ranges[v.ends[pos+1]:v.ends[pos]] }

func (v *viable) has(pos, count int) bool {
	for ranges := v.at(pos); len(ranges) > 0; ranges = ranges[2:] {
		if int(ranges[0]) <= count && count <= int(ranges[1]) {
			return true
		}
	}
	return false
}

// canMatch tells whether the rest of the pattern can match from the OpLoopHead at head with count iterations made
// and pos reached. It finds the counts of the loop when first asked.
func canMatch[M mode, T Unit](m *Machine, p *Code, s []T, head, pos, count int) bool {
	// A search for a given end, or for the farthest one, does not end at the first match.
	if m.target != anyEnd {
		return true
	}
	for i := range m.counts.viable {
		if m.counts.viable[i].head == head {
			return m.counts.viable[i].off || m.counts.viable[i].has(pos, count)
		}
	}
	found := find[M](m, p, s, head)
	m.counts.viable = append(m.counts.viable, found)
	return found.off || found.has(pos, count)
}

// canEnter tells whether the rest of the pattern can match from the loop of the OpLoop at pc, entered at pos.
func canEnter[M mode, T Unit](m *Machine, p *Code, s []T, pc, pos int) bool {
	return p.Insts[pc].Alt == 0 || canMatch[M](m, p, s, pc+1, pos, 0)
}

// iterateSets counts an iteration that ends at pos, as the OpLoopNext inst does, and reports false if the iteration
// is not to count or the rest of the pattern cannot match from it.
func iterateSets[M mode, T Unit](m *Machine, p *Code, inst *Inst, s []T, pos int) bool {
	head := inst.Out
	if m.counts.collecting == head {
		m.counts.ends = append(m.counts.ends, pos)
		return false
	}
	if inst.Arg2 != 0 && pos == m.regs[inst.Arg+1] {
		if !m.iterateEmpty(p, inst, len(s)-pos) {
			return false
		}
	} else {
		m.setReg(inst.Arg, m.regs[inst.Arg]+1)
	}
	return p.Insts[head-1].Alt == 0 || canMatch[M](m, p, s, head, pos, m.regs[inst.Arg])
}

// find returns the counts of the loop of the OpLoopHead at head. It runs what follows the loop, and one iteration,
// from each position, on the frames above those of the search.
func find[M mode, T Unit](m *Machine, p *Code, s []T, head int) viable {
	low, high := p.Insts[head-1].Arg2, p.Insts[head].Arg2
	table := viable{head: head, ends: make([]int32, len(s)+2)} //nolint:mnd // the position past the text too
	room := m.room() - len(table.ends)
	// A match of what follows the loop is found again from each position that it starts at, so the frames of those
	// matches are held to the backtracks that the search is allowed before it remembers failures.
	frames, allowed := 0, (backtracksPerUnit+p.Splits)*m.memo.stride+backtracksBase
	var set []int32
	for pos := len(s); pos >= 0; pos-- {
		set = set[:0]
		matched, used := follows[M](m, p, s, p.Insts[head].Alt, pos)
		if matched {
			set = append(set, int32(low), int32(high)) //nolint:gosec // counts are below the limit of the parser
		}
		empty := false
		for _, end := range iterationEnds[M](m, p, s, head, pos) {
			if end == pos {
				empty = true
				continue
			}
			set = appendBefore(set, table.at(end), high)
		}
		set = merged(set)
		// An iteration that takes nothing counts below the least count, so a count below one that can match there
		// can match too.
		if most := lastUpTo(set, low); empty && most > 0 {
			set = merged(append(set, 0, int32(most-1))) //nolint:gosec // below the least count
		}
		table.ranges = append(table.ranges, set...)
		table.ends[pos] = int32(len(table.ranges)) //nolint:gosec // below room
		if frames += used; len(table.ranges) > room || frames > allowed {
			return viable{head: head, off: true}
		}
	}
	m.counts.sparse.room -= (len(table.ends) + len(table.ranges)) * leastBits / sparseSlotBits
	return table
}

// room returns how many values of 32 bits the table leaves of maxMemoBits.
func (m *Machine) room() int {
	return (maxMemoBits-m.counts.rows*m.memo.stride)/leastBits - m.counts.leasts*m.memo.stride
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

// iterationEnds returns where an iteration of the loop of the OpLoopHead at head can end that begins at pos. The
// slice is valid until the next call.
func iterationEnds[M mode, T Unit](m *Machine, p *Code, s []T, head, pos int) []int {
	if m.counts.seen == nil {
		m.counts.seen = &seen{}
	}
	m.counts.seen.round++
	m.counts.ends = m.counts.ends[:0]
	m.counts.collecting = head
	m.stack = append(m.stack, frame{frameBranch, m.memo.marks + 1, pos})
	m.part = int32(p.Insts[head].Out) //nolint:gosec // below the limit on instructions
	execute[M, uncounted](m, p, s, pos)
	m.counts.collecting = 0
	return m.counts.ends
}

// seenSlots is how many branches of one iteration are held at once. A branch that falls out is only taken again.
const seenSlots = 1 << 8

// seen holds the branches that the collecting of the ends of one iteration has taken, each with its position.
type seen struct {
	taken [seenSlots][3]int // The round, the OpRecord of the branch, and the position.
	round int               // One for each iteration that is collected.
}

// unseen reports whether the branch whose OpRecord is at record is taken at pos for the first time while the ends of
// an iteration are collected. The ways on from it are the same each time, and so are the ends.
func (m *Machine) unseen(record, pos int) bool {
	entry := &m.counts.seen.taken[(record*hashStep+pos)%seenSlots]
	now := [3]int{m.counts.seen.round, record, pos}
	if *entry == now {
		return false
	}
	*entry = now
	return true
}

// hashStep spreads the branches of a body over the slots of seen.
const hashStep = 31
