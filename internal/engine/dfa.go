// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"slices"
	"strconv"
	"unicode"

	"github.com/tom96da/re7/internal/ast"
)

// A DFA is built from the instructions while it runs, one state at a time. A state is the threads that are alive, in
// the order of their priority, and what the character on the side already read is. Assertions are decided when the
// next character is known, which is when a state is left. A forward DFA finds where the leftmost match ends, and one
// over the program read from right to left finds where it starts.

// Kinds of the character on one side of a position.
const (
	kindEdge = 1 << iota // There is no character, as the text begins or ends there.
	kindWord
	kindTerminator
)

// endClass is the class of the edge of the text.
const endClass = 0

const bitsPerByte = 8

// keyBase is the base the instructions of a state are written in for its key.
const keyBase = 36

// Avoids memory without bound, as a search that makes more states starts again with none and gives up if that keeps
// happening.
const (
	maxStates = 4096
	maxResets = 2
)

// Avoids building states for long when each serves few characters, as a search that has made more than a few states
// gives up if it has made one for fewer than so many characters.
const (
	fewStates        = 256
	charsPerNewState = 10
)

// pageSize is how many characters a page of classes holds, so that the class of any character is two lookups away.
const pageSize = 256

// unknown is a transition that has not been computed.
const unknown = -1

type dstate struct {
	threads   []int // Instructions to go on from, highest priority first.
	kind      uint8
	searching bool  // A match can still start at a later position.
	next      []int // The state that each class leads to, times 2, plus 1 if a match ends before the character.
}

type dfa struct {
	code      *Code
	backward  bool
	consumers []int // The instructions that take a character, in the order of the classes' bits.
	byte      [256]int
	classes   []classInfo
	bySig     map[string]int
	pages     []*[pageSize]int // By character divided by pageSize, made on first use.
	scanned   int              // Characters read since the states were last dropped.
	states    []dstate
	index     map[string]int
	seen      []uint // Generation stamps of the instructions visited by a closure.
	stamp     uint
	buffer    []int
	resets    int
}

type classInfo struct {
	example rune
	kind    uint8
}

func newDFA(code *Code, backward bool) *dfa {
	made := &dfa{code: code, backward: backward, bySig: map[string]int{}}
	for pc := range code.Insts {
		if made.consumer(pc) {
			made.consumers = append(made.consumers, pc)
		}
	}
	made.classes = []classInfo{{kind: kindEdge}}
	for r := range rune(len(made.byte)) {
		made.byte[r] = made.classify(r)
	}
	made.reset()
	return made
}

func (d *dfa) reset() {
	d.scanned = 0
	d.states = d.states[:0]
	d.index = map[string]int{}
	d.seen = make([]uint, len(d.code.Insts))
	d.stamp = 0
}

// consumer reports whether pc takes a character in the direction of the DFA.
func (d *dfa) consumer(pc int) bool {
	switch d.code.Insts[pc].Op { //nolint:exhaustive // only these take a character
	case OpRune, OpRuneFold, OpAny, OpClass:
		// Read backward, a character is taken by OpBack, which applies the instruction after it.
		return !d.backward
	case OpBack:
		return d.backward
	}
	return false
}

func (d *dfa) takes(pc int, r rune) bool {
	inst := &d.code.Insts[pc]
	if d.backward {
		inst = &d.code.Insts[pc+1]
	}
	return d.code.accepts(inst, r)
}

// classOf returns the class of r, which is made the first time a character with its signature is seen.
func (d *dfa) classOf(r rune) int {
	if 0 <= r && r < 256 {
		return d.byte[r]
	}
	if d.pages == nil {
		d.pages = make([]*[pageSize]int, (unicode.MaxRune+1)/pageSize)
	}
	page := d.pages[r/pageSize]
	if page == nil {
		page = new([pageSize]int)
		for i := range page {
			page[i] = unknown
		}
		d.pages[r/pageSize] = page
	}
	if page[r%pageSize] == unknown {
		page[r%pageSize] = d.classify(r)
	}
	return page[r%pageSize]
}

func (d *dfa) classify(r rune) int {
	kind := d.kindOf(r)
	sig := make([]byte, 1, (len(d.consumers)+bitsPerByte-1)/bitsPerByte+1)
	sig[0] = kind
	for i, pc := range d.consumers {
		if i%bitsPerByte == 0 {
			sig = append(sig, 0)
		}
		if d.takes(pc, r) {
			sig[len(sig)-1] |= 1 << (i % bitsPerByte)
		}
	}
	if class, ok := d.bySig[string(sig)]; ok {
		return class
	}
	d.classes = append(d.classes, classInfo{example: r, kind: kind})
	class := len(d.classes) - 1
	d.bySig[string(sig)] = class
	return class
}

func (d *dfa) kindOf(r rune) uint8 {
	var kind uint8
	if isWord(r) {
		kind |= kindWord
	}
	if d.code.Terminators >= 0 && d.code.Sets[d.code.Terminators].Contains(r) {
		kind |= kindTerminator
	}
	return kind
}

// state returns the state of the threads, which is made if it is new.
func (d *dfa) state(threads []int, kind uint8, searching bool) int {
	var key []byte
	for _, t := range threads {
		key = strconv.AppendInt(key, int64(t), keyBase)
		key = append(key, ',')
	}
	key = append(key, kind)
	if searching {
		key = append(key, 1)
	}
	if id, ok := d.index[string(key)]; ok {
		return id
	}
	id := len(d.states)
	d.states = append(d.states, dstate{threads: append([]int(nil), threads...), kind: kind, searching: searching})
	d.index[string(key)] = id
	return id
}

// holds decides an assertion at a position, from the kinds of the characters before and after it.
func holds(a ast.Assertion, before, after uint8) bool {
	switch a { //nolint:exhaustive // the folded word boundaries keep a program from the DFA
	case ast.AssertBeginText:
		return before&kindEdge != 0
	case ast.AssertEndText:
		return after&kindEdge != 0
	case ast.AssertBeginLine:
		return before&(kindEdge|kindTerminator) != 0
	case ast.AssertEndLine:
		return after&(kindEdge|kindTerminator) != 0
	case ast.AssertWordBoundary:
		return before&kindWord != after&kindWord
	case ast.AssertNotWordBoundary:
		return before&kindWord == after&kindWord
	}
	return false
}

// step computes the transition of a state on a class, and returns the next state and whether a match ends before
// the character of the class.
func (d *dfa) step(id, class int) (int, bool) {
	if st := &d.states[id]; class < len(st.next) && st.next[class] != unknown {
		t := st.next[class]
		return t >> 1, t&1 != 0
	}
	info := d.classes[class]
	matched, searching := d.closure(id, info.kind)
	var threads []int
	if class != endClass {
		for _, pc := range d.buffer {
			if d.takes(pc, info.example) {
				threads = appendThread(threads, d.after(pc))
			}
		}
	}
	next := d.state(threads, info.kind, searching)
	// The states may have moved as one was added.
	st := &d.states[id]
	for class >= len(st.next) {
		st.next = append(st.next, unknown)
	}
	st.next[class] = next << 1
	if matched {
		st.next[class] |= 1
	}
	return next, matched
}

// closure puts in the buffer the consumers that the threads of a state reach before a character of kind, and
// reports whether a match ends there and whether a later match can still start.
func (d *dfa) closure(id int, kind uint8) (bool, bool) {
	current := &d.states[id]
	before, after := current.kind, kind
	if d.backward {
		before, after = kind, current.kind
	}
	d.stamp++
	d.buffer = d.buffer[:0]
	matched := false
	for _, t := range current.threads {
		if d.close(t, before, after, &matched) {
			break
		}
	}
	if !current.searching || matched {
		return matched, false
	}
	d.close(0, before, after, &matched)
	return matched, !matched
}

func appendThread(threads []int, pc int) []int {
	if slices.Contains(threads, pc) {
		return threads
	}
	return append(threads, pc)
}

// after returns where a thread goes on once the consumer at pc has taken a character.
func (d *dfa) after(pc int) int {
	if d.backward {
		return pc + BackInsts
	}
	return pc + 1
}

// close follows the instructions from pc that take no character, in the order of priority, and adds the consumers
// it reaches to the buffer. It reports true at a match, which cuts the threads of lower priority.
func (d *dfa) close(pc int, before, after uint8, matched *bool) bool {
	for {
		if d.seen[pc] == d.stamp {
			return false
		}
		d.seen[pc] = d.stamp
		inst := &d.code.Insts[pc]
		switch inst.Op { //nolint:exhaustive // a program with any other is not given a DFA
		case OpMatch:
			// Read backward, the earliest start is wanted, whatever the priority of the way to it.
			*matched = true
			return !d.backward
		case OpJmp:
			pc = inst.Out
		case OpSplit:
			if d.close(inst.Out, before, after, matched) {
				return true
			}
			pc = inst.Alt
		case OpSave, OpResetCaps, OpLoopMark, OpLoopCheck:
			pc++
		case OpAssert:
			if !holds(inst.Assert, before, after) {
				return false
			}
			pc++
		default:
			d.buffer = append(d.buffer, pc)
			return false
		}
	}
}

// matchEnd returns where the leftmost match at from or later ends, or -1. It returns false if it gave up.
func matchEnd[M mode, T Unit](machine *dfa, s []T, from int) (int, bool) {
	kind := uint8(kindEdge)
	if from > 0 {
		r, _ := prev[M](s, from)
		kind = machine.classes[machine.classOf(r)].kind
	}
	machine.resets = 0
	id := machine.state([]int{0}, kind, true)
	end := -1
	for pos := from; ; {
		r, w := next[M](s, pos)
		class := endClass
		if w > 0 {
			class = machine.classOf(r)
		}
		var matched bool
		if id, matched = machine.step(id, class); matched {
			end = pos
		}
		if w == 0 || machine.dead(id) {
			return end, true
		}
		if !machine.bounded(&id) {
			return 0, false
		}
		pos += w
	}
}

// dead reports whether no match can come from the state.
func (d *dfa) dead(id int) bool {
	st := &d.states[id]
	return !st.searching && len(st.threads) == 0
}

// bounded keeps the states within their bound, and reports false if the search is to give up.
func (d *dfa) bounded(id *int) bool {
	d.scanned++
	switch {
	case len(d.states) > fewStates && d.scanned < len(d.states)*charsPerNewState:
		return false
	case len(d.states) > maxStates:
		return d.restart(id)
	}
	return true
}

// matchStart returns where the match that ends at end starts at the earliest, no earlier than from.
func matchStart[M mode, T Unit](machine *dfa, s []T, from, end int) (int, bool) {
	kind := uint8(kindEdge)
	if end < len(s) {
		r, _ := next[M](s, end)
		kind = machine.classes[machine.classOf(r)].kind
	}
	machine.resets = 0
	id := machine.state([]int{0}, kind, false)
	start := -1
	for pos := end; ; {
		class, w := endClass, 0
		if pos > 0 {
			var r rune
			r, w = prev[M](s, pos)
			class = machine.classOf(r)
		}
		var matched bool
		if id, matched = machine.step(id, class); matched {
			start = pos
		}
		if w == 0 || pos <= from || machine.dead(id) {
			return start, true
		}
		if !machine.bounded(&id) {
			return 0, false
		}
		pos -= w
	}
}

// restart drops the states but the one at id, and reports false if that has happened too often.
func (d *dfa) restart(id *int) bool {
	d.resets++
	if d.resets > maxResets {
		return false
	}
	kept := d.states[*id]
	d.reset()
	*id = d.state(kept.threads, kept.kind, kept.searching)
	return true
}

// searchDFA looks for the leftmost match at from or later with the DFAs, and fills m.caps with it. It reports false
// in the second result if it gave up, and the search is to go on as before.
func searchDFA[M mode, T Unit](p *Code, m *Machine, s []T, from int) (bool, bool) {
	if m.dfas[0] == nil {
		reversed := p.reversed()
		if reversed == nil {
			return false, false
		}
		m.dfas[0], m.dfas[1] = newDFA(p, false), newDFA(reversed, true)
	}
	end, ok := matchEnd[M](m.dfas[0], s, from)
	if !ok || end < 0 {
		return false, ok
	}
	start, ok := matchStart[M](m.dfas[1], s, from, end)
	if !ok || start < 0 {
		return false, false
	}
	if p.NumGroups == 0 {
		m.caps[0], m.caps[1] = start, end
		return true, true
	}
	// The captures come from a run at the start, which ends where the DFA found.
	if run[M](m, p, s, start) {
		return true, true
	}
	return false, false
}

// reversed returns Reverse once made, or nil if it cannot be.
func (p *Code) reversed() *Code {
	if known := p.backward.Load(); known != nil {
		return known
	}
	made := p.Reverse()
	if made == nil {
		return nil
	}
	p.backward.CompareAndSwap(nil, made)
	return p.backward.Load()
}

// dfaAfter is how many starts a search tries before it gives the rest to the DFAs.
const dfaAfter = 8
