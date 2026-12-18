// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"math/bits"
	"slices"
)

// A branch that failed at a position can match there once a group that a back reference reads holds another span.
// A failure is then kept with the capture slots that a back reference can read before they are set again, and so a
// search takes time in proportion to the states of those slots that it meets.

const (
	// Avoids a key of more than a word of slots, and the cost of finding the slots that each branch needs.
	maxKeyedSlots = 64
	// Avoids a table of more than 128 MiB, half of it keys and half the index, so that a search that needs more
	// remembers no more failures.
	maxKeyedValues  = 1 << 24
	maxKeyedEntries = 1 << 22
	firstIndex      = 1 << 10
	// The row and the position, which begin an entry.
	entryHead = 2
	growth    = 2
	hashSeed  = 0x9e3779b97f4a7c15
	hashMul   = 0xbf58476d1ce4e5b9
)

// keyed is a set of failures in open addressing.
type keyed struct {
	index []int32 // Where an entry starts in keys, plus one, or zero for none.
	keys  []int32 // Each entry is its row, the position, and the value of each slot that the branch of the row needs.
	// How many slots each entry holds, in the order of keys. Avoids a value for it in each entry, which would leave
	// room for fewer entries.
	slots []uint8
	used  int // How many entries there are.
}

// Keyable tells whether the failures of p can be remembered with the slots that its back references read.
func Keyable(p *Code) bool {
	// Taking a branch only once at a position would need the slots as well, which no dialect with back references asks.
	return !p.VisitOnce && len(p.readSlots()) <= maxKeyedSlots
}

// readSlots returns in order the capture slots that a back reference can read.
func (p *Code) readSlots() []int {
	var slots []int
	for i := range p.Insts {
		if inst := &p.Insts[i]; inst.Op == OpBackref || inst.Op == OpBackrefFold {
			slots = p.appendRead(slots, inst)
		}
	}
	slices.Sort(slots)
	return slices.Compact(slots)
}

// appendRead appends the slots of the groups that inst can read, which with a shared name are all that have it.
func (p *Code) appendRead(slots []int, inst *Inst) []int {
	first := inst.Arg
	if inst.Arg2 == 0 {
		return append(slots, SlotsPerGroup*first, SlotsPerGroup*first+1)
	}
	names := p.Names.ByNumber
	for group := first; group < len(names); group++ {
		if names[group] == names[first] {
			slots = append(slots, SlotsPerGroup*group, SlotsPerGroup*group+1)
		}
	}
	return slots
}

// keyedInsts returns the copy of the program that remembers failures with the slots.
func (p *Code) keyedInsts() []Inst {
	read := p.readSlots()
	live := p.live(read)
	insts := slices.Clone(p.Insts)
	marks := len(insts)
	// An OpMarkKeyed for each remembered branch follows the program.
	for pc := range p.Insts {
		if insts[pc].Op == OpSplit && insts[pc].Arg2 != Unremembered {
			insts = append(insts, Inst{Op: OpMarkKeyed, Arg: pc})
		}
	}
	mark := marks
	for pc := range p.Insts {
		if insts[pc].Op != OpSplit {
			continue
		}
		insts[pc].Op = OpSplitKeyed
		if insts[pc].Arg2 == Unremembered {
			continue
		}
		insts[pc].Arg2 = mark
		insts[mark].Out = len(insts)
		// The slots of the branch follow as OpSave instructions that only hold them in Arg, and then the OpLevel of the
		// counted loops around it.
		for set := live[pc]; set != 0; set &= set - 1 {
			insts = append(insts, Inst{Op: OpSave, Arg: read[bits.TrailingZeros64(set)]})
		}
		insts[mark].Alt = len(insts)
		levels, _, _ := p.levels(&p.Insts[pc], false)
		insts[mark].Arg2 = len(levels)
		insts = append(insts, levels...)
		mark++
	}
	return insts
}

// live returns for each instruction the read slots, as bits in the order of read, that a back reference can read
// from there before they are set again. Leaving out the others keeps one failure for states that differ only in them.
func (p *Code) live(read []int) []uint64 {
	bit := make(map[int]uint64, len(read))
	for i, slot := range read {
		bit[slot] = 1 << i
	}
	uses, kills := make([]uint64, len(p.Insts)), make([]uint64, len(p.Insts))
	for pc := range p.Insts {
		uses[pc], kills[pc] = p.access(pc, bit)
	}
	predecessors := predecessorsOf(p.Insts)
	live := make([]uint64, len(p.Insts))
	// Avoids reading the program again and again, as only the predecessors of a change can change.
	queued := make([]bool, len(p.Insts))
	work := make([]int, 0, len(p.Insts))
	for pc := range p.Insts {
		work = append(work, pc)
		queued[pc] = true
	}
	for len(work) > 0 {
		pc := work[len(work)-1]
		work = work[:len(work)-1]
		queued[pc] = false
		if in := uses[pc] | after(p.Insts, live, pc)&^kills[pc]; in != live[pc] {
			live[pc] = in
			for _, before := range predecessors[pc] {
				if !queued[before] {
					queued[before] = true
					work = append(work, before)
				}
			}
		}
	}
	return live
}

// after returns the slots that are live where the instruction at pc can go on.
func after(insts []Inst, live []uint64, pc int) uint64 {
	var out uint64
	for _, next := range successors(insts, pc) {
		if next >= 0 {
			out |= live[next]
		}
	}
	return out
}

// access returns the slots that the instruction at pc reads and those that it sets.
func (p *Code) access(pc int, bit map[int]uint64) (uint64, uint64) {
	var uses, kills uint64
	switch inst := &p.Insts[pc]; inst.Op { //nolint:exhaustive // only these read or set a slot
	case OpBackref, OpBackrefFold:
		for _, slot := range p.appendRead(nil, inst) {
			uses |= bit[slot]
		}
	case OpSave:
		kills = bit[inst.Arg]
	case OpResetCaps:
		for slot := inst.Arg; slot < inst.Arg2; slot++ {
			kills |= bit[slot]
		}
	}
	return uses, kills
}

func predecessorsOf(insts []Inst) [][]int {
	predecessors := make([][]int, len(insts))
	for pc := range insts {
		for _, next := range successors(insts, pc) {
			if next >= 0 {
				predecessors[next] = append(predecessors[next], pc)
			}
		}
	}
	return predecessors
}

// successors returns where the instruction at pc can go on, with -1 for none.
func successors(insts []Inst, pc int) [2]int {
	switch inst := &insts[pc]; inst.Op { //nolint:exhaustive // the others go on at the next instruction
	case OpSplit, OpLoopHead:
		return [2]int{inst.Out, inst.Alt}
	case OpJmp, OpLoopNext:
		return [2]int{inst.Out, -1}
	case OpMatch, OpNotEnd:
		return [2]int{-1, -1}
	case OpNot:
		// The body, and what follows it once the body fails.
		return [2]int{pc + 1, inst.Out}
	}
	return [2]int{pc + 1, -1}
}

func (m *Machine) enterKeyed(p *Code, inst *Inst, pos int) bool {
	m.learned.trial.entered++
	if inst.Arg2 == Unremembered {
		return true
	}
	mark := &p.Insts[inst.Arg2]
	row := inst.Arg
	// Avoids a call for a branch outside every loop.
	if inst.Within > 0 {
		row = m.row(p, inst, p.Insts[mark.Alt:mark.Alt+mark.Arg2], pos)
	}
	if _, found := m.memo.keyed.find(p, mark, row, pos, m.caps); found {
		return false
	}
	m.stack = append(m.stack, frame{frameBranch, inst.Arg2, pos})
	return true
}

// markKeyed remembers that the branch of mark has failed at pos. Backtracking to the mark has restored the registers
// and the slots that the branch had.
func (m *Machine) markKeyed(p *Code, mark *Inst, pos int) {
	branch := &p.Insts[mark.Arg]
	row := branch.Arg
	// Avoids a call for a branch outside every loop.
	if branch.Within > 0 {
		row = m.row(p, branch, p.Insts[mark.Alt:mark.Alt+mark.Arg2], pos)
	}
	m.memo.keyed.add(p, mark, row, pos, m.caps)
}

func (k *keyed) reset() {
	k.keys, k.slots = k.keys[:0], k.slots[:0]
	clear(k.index)
	// Avoids clearing at each later reset an index as large as the largest search needed, and growing it again for a
	// search that needs as much as the last one.
	size := len(k.index)
	for size > firstIndex && size/growth >= growth*k.used {
		size /= growth
	}
	k.index = k.index[:size]
	k.used = 0
}

func hashKey(p *Code, mark *Inst, row, pos int, caps []int) uint64 {
	h := mix(hashSeed, row)
	h = mix(h, pos)
	for _, slot := range p.Insts[mark.Out:mark.Alt] {
		h = mix(h, caps[slot.Arg])
	}
	return h ^ h>>31
}

// hashEntry returns the hash of the entry at start, which holds n slots.
func (k *keyed) hashEntry(start, n int) uint64 {
	h := uint64(hashSeed)
	for _, value := range k.keys[start : start+entryHead+n] {
		h = mix(h, int(value))
	}
	return h ^ h>>31
}

func mix(h uint64, value int) uint64 {
	return (h ^ h>>29 ^ uint64(value)) * hashMul //nolint:gosec // only mixed
}

// find returns where the failure of the branch of mark in row at pos, with the slots of mark in caps, is in the
// index, or where it would go.
func (k *keyed) find(p *Code, mark *Inst, row, pos int, caps []int) (int, bool) {
	if len(k.index) == 0 {
		return 0, false
	}
	mask := len(k.index) - 1
	for i := int(hashKey(p, mark, row, pos, caps)) & mask; ; i = (i + 1) & mask { //nolint:gosec // only the low bits
		start := int(k.index[i])
		if start == 0 {
			return i, false
		}
		if k.equal(p, start-1, mark, row, pos, caps) {
			return i, true
		}
	}
}

func (k *keyed) equal(p *Code, start int, mark *Inst, row, pos int, caps []int) bool {
	if int(k.keys[start]) != row || int(k.keys[start+1]) != pos {
		return false
	}
	for i, slot := range p.Insts[mark.Out:mark.Alt] {
		if int(k.keys[start+entryHead+i]) != caps[slot.Arg] {
			return false
		}
	}
	return true
}

// add remembers a failure of the branch of mark in row at pos, with the slots of mark in caps.
func (k *keyed) add(p *Code, mark *Inst, row, pos int, caps []int) {
	if len(k.keys)+entryHead+mark.Alt-mark.Out > maxKeyedValues || k.used == maxKeyedEntries {
		return
	}
	if growth*(k.used+1) > len(k.index) {
		k.grow()
	}
	i, found := k.find(p, mark, row, pos, caps)
	if found {
		return
	}
	k.index[i] = int32(len(k.keys) + 1) //nolint:gosec // below maxKeyedValues
	// A keyed program is not run on a text of more than math.MaxInt32 units, and its rows are no more than MaxRows.
	k.keys = append(k.keys, int32(row), int32(pos)) //nolint:gosec // see above
	for _, slot := range p.Insts[mark.Out:mark.Alt] {
		k.keys = append(k.keys, int32(caps[slot.Arg])) //nolint:gosec // within the text
	}
	k.slots = append(k.slots, uint8(mark.Alt-mark.Out)) //nolint:gosec // no more than maxKeyedSlots
	k.used++
}

func (k *keyed) grow() {
	// Avoids allocating again an index that a reset cut short.
	if size := max(firstIndex, growth*len(k.index)); size <= cap(k.index) {
		k.index = k.index[:size]
		clear(k.index)
	} else {
		k.index = make([]int32, size)
	}
	mask := len(k.index) - 1
	start := 0
	for _, n := range k.slots {
		i := int(k.hashEntry(start, int(n))) & mask //nolint:gosec // only the low bits
		for k.index[i] != 0 {
			i = (i + 1) & mask
		}
		k.index[i] = int32(start + 1)
		start += entryHead + int(n)
	}
}
