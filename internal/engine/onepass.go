// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"math"
	"slices"
	"unicode"

	"github.com/tom96da/re7/internal/ast"
)

// A program is one-pass when the next character alone tells the way that a run goes on. From each place where a run
// stands, which is before the first instruction or after one that took a character, the ways through the instructions
// that take none lead to instructions that take no character in common, and to the match at most once. A run then
// keeps no stack and goes from place to place, one character at a time. Where the run passes over a way to the match
// for a way that takes the next character, the match ends there if the run fails later.

type onePass struct {
	places []place // The first is where a run starts. Nil if the program is not one-pass.
	// The class of each character below lowLimit. The characters of a class are taken by the same instructions.
	class [lowLimit]uint8
}

// place is where a run stands, with the steps it can take from there.
type place struct {
	low   []uint16 // By the class of a character below lowLimit, the step that takes it plus one, or 0.
	steps []step   // In the order of their priority.
	final *step    // The way to the match, or nil.
	ahead int      // How many steps come before the way to the match in priority.
}

// step is a way from a place through the instructions that take no character.
type step struct {
	consumer int   // The instruction at its end, which takes the next character, or -1 on the way to the match.
	to       int   // The place after the consumer.
	checks   []int // The assertions and checks of length on the way.
	slots    []slot
	ending   bool // A check on the way holds only at the end of the text.
}

type slot struct {
	index int32
	clear bool // The slot is unset rather than given the position.
}

const maxSteps = math.MaxUint16 - 1

// maxFolded is how many characters of a set that ignores case are folded at most, past which the set is taken to
// hold every character.
const maxFolded = 1 << 16

// passes returns how the program is run one-pass once found, with no places if it cannot be.
func (p *Code) passes() *onePass {
	if known := p.Plan.onePass.Load(); known != nil {
		return known
	}
	// Avoids finding the places at each compile, which a program that is never run this way would not repay.
	p.Plan.onePass.CompareAndSwap(nil, onePassOf(p))
	return p.Plan.onePass.Load()
}

// pick returns the step that takes r, a character from lowLimit, or -1.
func (here *place) pick(p *Code, r rune) int {
	for i := range here.steps {
		if p.accepts(&p.Insts[here.steps[i].consumer], r) {
			return i
		}
	}
	return -1
}

type surveyor struct {
	code    *Code
	one     *onePass
	classes []rune // A character of each class.
	pcs     []int  // The instruction where each place begins.
	index   []int  // The place that begins at each instruction, plus one, or 0.
	seen    []int  // The walk that last went through each instruction.
	walk    int
	checks  []int  // Those of the way being followed.
	slots   []slot // Those of the way being followed.
	sets    [][]ast.Range
}

func onePassOf(p *Code) *onePass {
	b := surveyor{
		code: p, one: &onePass{}, index: make([]int, len(p.Insts)+1), seen: make([]int, len(p.Insts)),
		sets: make([][]ast.Range, len(p.Insts)),
	}
	b.placeOf(0)
	for i := 0; i < len(b.pcs); i++ { //nolint:intrange // places are added while the loop goes
		filled, ok := b.fill(b.pcs[i])
		if !ok {
			return &onePass{}
		}
		b.one.places[i] = filled
	}
	// Avoids putting the characters in classes for a program that is not one-pass, which takes longer than finding that.
	b.classify()
	for i := range b.one.places {
		b.lowSteps(&b.one.places[i])
	}
	return b.one
}

func (b *surveyor) classify() {
	var consumers []int
	for pc := range b.code.Insts {
		switch b.code.Insts[pc].Op { //nolint:exhaustive // only these take a character
		case OpRune, OpRuneFold, OpAny, OpClass:
			consumers = append(consumers, pc)
		}
	}
	signatures := map[string]uint8{}
	signature := make([]byte, (len(consumers)+bitsPerByte-1)/bitsPerByte)
	for r := range rune(lowLimit) {
		clear(signature)
		for i, pc := range consumers {
			if b.code.accepts(&b.code.Insts[pc], r) {
				signature[i/bitsPerByte] |= 1 << (i % bitsPerByte)
			}
		}
		class, ok := signatures[string(signature)]
		if !ok {
			class = uint8(len(b.classes)) //nolint:gosec // there are at most lowLimit classes
			signatures[string(signature)] = class
			b.classes = append(b.classes, r)
		}
		b.one.class[r] = class
	}
}

func (b *surveyor) placeOf(pc int) int {
	if b.index[pc] == 0 {
		b.pcs = append(b.pcs, pc)
		b.one.places = append(b.one.places, place{})
		b.index[pc] = len(b.pcs)
	}
	return b.index[pc] - 1
}

// fill reports false if the next character cannot tell the steps of the place apart.
func (b *surveyor) fill(pc int) (place, bool) {
	var here place
	b.walk++
	b.checks, b.slots = b.checks[:0], b.slots[:0]
	ok := b.follow(pc, &here) && !b.overlap(here.steps)
	return here, ok
}

func (b *surveyor) lowSteps(here *place) {
	here.low = make([]uint16, len(b.classes))
	for class, r := range b.classes {
		for i := range here.steps {
			if b.code.accepts(&b.code.Insts[here.steps[i].consumer], r) {
				here.low[class] = uint16(i + 1)
				break
			}
		}
	}
}

// follow reports false if two ways meet, or if one goes through an instruction that a one-pass run does not go through.
func (b *surveyor) follow(pc int, here *place) bool {
	for {
		if b.seen[pc] == b.walk {
			return false
		}
		b.seen[pc] = b.walk
		inst := &b.code.Insts[pc]
		switch inst.Op { //nolint:exhaustive // a program with any other is not one-pass
		case OpRune, OpRuneFold, OpAny, OpClass:
			return b.take(pc, here)
		case OpMatch:
			return b.finish(here)
		case OpJmp:
			pc = inst.Out
		case OpSplit:
			checks, slots := len(b.checks), len(b.slots)
			if !b.follow(inst.Out, here) {
				return false
			}
			b.checks, b.slots = b.checks[:checks], b.slots[:slots]
			pc = inst.Alt
		case OpSave:
			b.slots = append(b.slots, slot{index: int32(inst.Arg)}) //nolint:gosec // slots are few
			pc++
		case OpResetCaps:
			for i := inst.Arg; i < inst.Arg2; i++ {
				b.slots = append(b.slots, slot{index: int32(i), clear: true}) //nolint:gosec // slots are few
			}
			pc++
		case OpAssert, OpNeed:
			b.checks = append(b.checks, pc)
			pc++
		default:
			return false
		}
	}
}

// take reports false if there are too many steps to tell apart.
func (b *surveyor) take(pc int, here *place) bool {
	if len(here.steps) == maxSteps {
		return false
	}
	here.steps = append(here.steps, b.step(pc, b.placeOf(pc+1)))
	return true
}

// finish reports false if there is a way to the match already.
func (b *surveyor) finish(here *place) bool {
	if here.final != nil {
		return false
	}
	final := b.step(-1, 0)
	here.final, here.ahead = &final, len(here.steps)
	return true
}

func (b *surveyor) step(consumer, to int) step {
	made := step{consumer: consumer, to: to, checks: slices.Clone(b.checks), slots: slices.Clone(b.slots)}
	for _, pc := range b.checks {
		inst := &b.code.Insts[pc]
		made.ending = made.ending || inst.Op == OpAssert && inst.Assert == ast.AssertEndText
	}
	return made
}

func (b *surveyor) overlap(steps []step) bool {
	var all []ast.Range
	for i := range steps {
		pc := steps[i].consumer
		if b.sets[pc] == nil {
			b.sets[pc] = b.code.takenBy(&b.code.Insts[pc])
		}
		all = append(all, b.sets[pc]...)
	}
	// The ranges of one step are apart, so ranges that meet are of two steps.
	slices.SortFunc(all, func(x, y ast.Range) int { return int(x.Lo) - int(y.Lo) })
	for i := 1; i < len(all); i++ {
		if all[i].Lo <= all[i-1].Hi {
			return true
		}
		all[i].Hi = max(all[i].Hi, all[i-1].Hi)
	}
	return false
}

var everything = []ast.Range{{Lo: 0, Hi: unicode.MaxRune}} //nolint:gochecknoglobals // never changed

// takenBy returns ranges that hold every character the instruction takes, in order, and may hold more.
func (p *Code) takenBy(inst *Inst) []ast.Range {
	switch inst.Op { //nolint:exhaustive // only the opcodes that take a character come here
	case OpRune:
		return []ast.Range{{Lo: inst.Rune, Hi: inst.Rune}}
	case OpRuneFold:
		return sorted(orbit(nil, inst.Rune))
	case OpClass:
		return classRanges(&p.Sets[inst.Arg])
	}
	return everything
}

// orbit appends r and its case variants as ranges of one character.
func orbit(ranges []ast.Range, r rune) []ast.Range {
	ranges = append(ranges, ast.Range{Lo: r, Hi: r})
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		ranges = append(ranges, ast.Range{Lo: f, Hi: f})
	}
	return ranges
}

func classRanges(s *Set) []ast.Range {
	held := sorted(s.Ranges)
	if s.Fold {
		size := 0
		for _, rg := range held {
			size += int(rg.Hi-rg.Lo) + 1
		}
		// Every character, as the complement of a set that held more than the class would hold too few.
		if size > maxFolded {
			return everything
		}
		var folded []ast.Range
		for _, rg := range held {
			for r := rg.Lo; r <= rg.Hi; r++ {
				folded = orbit(folded, r)
			}
		}
		held = sorted(folded)
	}
	if !s.Negate {
		return held
	}
	var complement []ast.Range
	low := rune(0)
	for _, rg := range held {
		if rg.Lo > low {
			complement = append(complement, ast.Range{Lo: low, Hi: rg.Lo - 1})
		}
		low = max(low, rg.Hi+1)
	}
	if low <= unicode.MaxRune {
		complement = append(complement, ast.Range{Lo: low, Hi: unicode.MaxRune})
	}
	return complement
}

// noOther is where a run that failed passed over no way to the match.
const noOther = -1

// capturePass reports false if the run did not reach the match, which leaves m.caps unset.
func capturePass[M mode, T Unit](p *Code, one *onePass, m *Machine, s []T, start, end int) bool {
	if matched, _ := pass[M](p, one, m, s, start, end); matched {
		return true
	}
	m.reset()
	return false
}

// passAt looks for a match at start and fills m.caps with it. It reports false in the second result if the runs could
// not tell whether there is one, which leaves m.caps unset.
func passAt[M mode, T Unit](p *Code, one *onePass, m *Machine, s []T, start int) (bool, bool) {
	matched, other := pass[M](p, one, m, s, start, anyEnd)
	if matched {
		return true, true
	}
	m.reset()
	if other == noOther {
		return false, true
	}
	if matched, _ = pass[M](p, one, m, s, start, other); matched {
		return true, true
	}
	m.reset()
	return false, false
}

// pass runs from start to a match that ends at end, or to the first match if end is anyEnd. It returns whether it
// reached one and, if not, where the last way to the match that it passed over ends, or noOther.
//
//nolint:cyclop,gocognit,nestif // one loop keeps the steps of a run in one place
func pass[M mode, T Unit](p *Code, one *onePass, m *Machine, s []T, start, end int) (bool, int) {
	here, other := &one.places[0], noOther
	for pos := start; ; {
		if pos == end {
			return here.final != nil && enter[M](p, here.final, m, s, pos), other
		}
		r, w := next[M](s, pos)
		chosen := -1
		switch {
		case w == 0:
		// Avoids a call for a character below lowLimit, as most characters of most text are.
		case 0 <= r && r < lowLimit:
			// Avoids testing the steps one by one, as the class of the character tells the step.
			chosen = int(here.low[one.class[r]]) - 1
		default:
			chosen = here.pick(p, r)
		}
		if final := here.final; final != nil && end == anyEnd {
			if chosen < 0 || chosen >= here.ahead {
				if enter[M](p, final, m, s, pos) {
					return true, other
				}
			} else if len(final.checks) == 0 || !final.ending && checked[M](p, final, s, pos) {
				// The match that ends here comes after the step chosen, so it is the one if that step leads nowhere.
				// Avoids checking a way that holds only at the end of the text, as a character follows.
				other = pos
			}
		}
		if chosen < 0 {
			return false, other
		}
		taken := &here.steps[chosen]
		// Avoids a call for a step that has nothing to do on its way, as most have.
		if (len(taken.checks) > 0 || len(taken.slots) > 0) && !enter[M](p, taken, m, s, pos) {
			return false, other
		}
		pos += w
		here = &one.places[taken.to]
	}
}

// enter reports false if a check fails, which leaves m.caps as it was.
func enter[M mode, T Unit](p *Code, st *step, m *Machine, s []T, pos int) bool {
	if len(st.checks) > 0 && !checked[M](p, st, s, pos) {
		return false
	}
	for _, sl := range st.slots {
		if sl.clear {
			m.caps[sl.index] = unset
		} else {
			m.caps[sl.index] = pos
		}
	}
	return true
}

func checked[M mode, T Unit](p *Code, st *step, s []T, pos int) bool {
	for _, pc := range st.checks {
		inst := &p.Insts[pc]
		if inst.Op == OpNeed {
			if len(s)-pos < inst.Arg {
				return false
			}
		} else if !check[M](inst.Assert, &p.Sets[inst.Arg], s, pos) {
			return false
		}
	}
	return true
}
