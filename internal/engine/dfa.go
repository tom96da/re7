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
	tried     bool  // The needles have been looked for, and accel is nil if there are none.
	next      []int // The state that each class leads to, shifted by stepBits, with the flags of the step.
	accel     *accel
}

type dfa struct {
	code       *Code
	backward   bool
	consumers  []int // The instructions that take a character, in the order of the classes' bits.
	byte       [256]int
	classes    []classInfo
	bySig      map[string]int
	pages      []*[pageSize]int // By character divided by pageSize, made on first use.
	scanned    int              // Characters read since the states were last dropped.
	few        int              // States that a scan may make before it counts the characters read for them.
	inherited  int              // States made before the scan began that the characters read do not pay for.
	forgiven   int              // Characters that the inherited states were owed when the scan began.
	states     []dstate
	index      map[string]int
	seen       []uint // Generation stamps of the instructions visited by a closure.
	stamp      uint
	buffer     []int
	key        []byte
	resets     int
	kinds      uint8            // The kinds that the assertions of the program tell apart.
	starts     [startKeys]int32 // The first states by their kind and whether they search, plus one, or 0.
	parted     int8             // Whether the spans are made, 1, or cannot be, -1.
	high       []span           // The classes of the characters beyond the byte table, in order.
	scratch    []int
	leavingBuf []bool
	shorts     int    // How many skips in a row were short.
	holdLen    int    // How many units the next hold lasts.
	hold       int    // The position from which a seek is made again, past which a seek is not, when reading backward.
	counted    int    // The position up to which the units that were read are counted for the checkpoint.
	checkpoint func() // The checkpoint of the search that reads with it, which is called as the skips go by.
	left       int    // The units that may go by before checkpoint is called.
}

// startKeys is how many first states can be told by kind and by whether they search.
const startKeys = 2 << 3

type classInfo struct {
	example rune
	kind    uint8
}

func newDFA(code *Code, backward bool) *dfa {
	made := &dfa{code: code, backward: backward, bySig: map[string]int{}, kinds: kindEdge}
	// Keeps a state from being split by kinds of characters that no assertion asks about, which also lets it lead
	// back to itself.
	for i := range code.Insts {
		if code.Insts[i].Op != OpAssert {
			continue
		}
		switch code.Insts[i].Assert { //nolint:exhaustive // the others look at the edges only
		case ast.AssertWordBoundary, ast.AssertNotWordBoundary:
			made.kinds |= kindWord
		case ast.AssertBeginLine, ast.AssertEndLine:
			made.kinds |= kindTerminator
		}
	}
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
	d.scanned, d.inherited, d.forgiven = 0, 0, 0
	d.states = d.states[:0]
	d.index = map[string]int{}
	d.seen = make([]uint, len(d.code.Insts))
	d.stamp = 0
	d.starts = [startKeys]int32{}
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
	// Avoids a call for a character below 256, as most characters of most text are.
	if 0 <= r && r < 256 {
		return d.byte[r]
	}
	return d.paged(r)
}

func (d *dfa) paged(r rune) int {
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
	if t := d.code.Terminators; t >= 0 && d.code.Sets[t].Contains(r) {
		kind |= kindTerminator
	}
	return kind & d.kinds
}

// start returns the first state of a search.
func (d *dfa) start(kind uint8, searching bool) int {
	key := int(kind) << 1
	if searching {
		key++
	}
	// Avoids making the key of the state and looking it up for each search, which a short text feels.
	if id := d.starts[key]; id > 0 {
		return int(id) - 1
	}
	id := d.state([]int{0}, kind, searching)
	d.starts[key] = int32(id) + 1 //nolint:gosec // the states are bounded by maxStates
	return id
}

// state returns the state of the threads, which is made if it is new.
func (d *dfa) state(threads []int, kind uint8, searching bool) int {
	// Avoids making a key for each lookup, as a search looks up its first state.
	key := d.key[:0]
	for _, t := range threads {
		key = strconv.AppendInt(key, int64(t), keyBase)
		key = append(key, ',')
	}
	key = append(key, kind)
	if searching {
		key = append(key, 1)
	}
	d.key = key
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
func (d *dfa) step(id, class int) (int, int) {
	if st := &d.states[id]; class < len(st.next) && st.next[class] != unknown {
		t := st.next[class]
		return t >> stepBits, t & stepFlags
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
	current := &d.states[id]
	for class >= len(current.next) {
		current.next = append(current.next, unknown)
	}
	flags := 0
	if matched {
		flags |= stepMatched
	}
	if d.dead(next) {
		flags |= stepDead
	}
	current.next[class] = next<<stepBits | flags
	// Avoids looking for needles while the states are many, as they then serve few characters each.
	if next == id && flags&stepDead == 0 && !current.tried && len(d.states) <= fewStates {
		d.accelerate(id)
	}
	return next, flags
}

// The flags of a transition, kept with the state it leads to.
const (
	stepMatched = 1 << iota // A match ends before the character.
	stepDead                // No match can come from the state.
)

// stepBits is how many bits the flags of a transition take.
const (
	stepBits  = 2
	stepFlags = 1<<stepBits - 1
)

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
		// A way that lacks the text it needs dies on its own in a DFA.
		case OpSave, OpResetCaps, OpLoopMark, OpLoopCheck, OpNeed:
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

// matchEnd returns where the leftmost match at from or later ends, or -1, and where it stopped reading. With searching
// false, it looks only for a match that starts at from. It returns false if it gave up.
func matchEnd[M mode, T Unit](machine *dfa, s []T, from int, searching bool) (int, int, bool) {
	kind := uint8(kindEdge)
	if from > 0 {
		r, _ := prev[M](s, from)
		kind = machine.classes[machine.classOf(r)].kind
	}
	machine.begin(len(s) - from)
	machine.shorts, machine.hold, machine.holdLen = 0, 0, holdUnits
	machine.counted = from
	id := machine.start(kind, searching)
	end, steps := -1, 0
	for pos := from; ; {
		r, w := next[M](s, pos)
		class := endClass
		if w > 0 {
			class = machine.classOf(r)
		}
		var flags int
		if id, flags = machine.step(id, class); flags&stepMatched != 0 {
			end = pos
		}
		if w == 0 || flags&stepDead != 0 {
			machine.scanned += steps
			return end, pos, true
		}
		steps++
		// Avoids keeping count of the states while they are few, the inherited ones left out.
		if len(machine.states)-machine.inherited > machine.few && !machine.bounded(&id, &steps) {
			return 0, 0, false
		}
		// Avoids skipping in text where the skips are short, as taking the steps is cheaper there.
		if pos += w; pos >= machine.hold {
			pos, id, end, steps = skipAhead[M](machine, s, pos, id, end, steps)
		}
	}
}

func (d *dfa) begin(units int) {
	d.resets = 0
	d.inherited, d.forgiven, d.few = 0, 0, fewStates
	owed := len(d.states)*charsPerNewState - d.scanned
	// Avoids the states that no characters paid for growing past their bound over many scans.
	if owed > 0 && len(d.states) > maxStates-fewStates {
		d.reset()
		owed = 0
	}
	if owed > 0 && len(d.states) > fewStates {
		// Avoids a scan giving up at once for the states of earlier scans that the characters read did not pay for.
		d.inherited, d.forgiven = len(d.states), owed
		// Avoids a scan making more states before counting them than the units left in the text could pay for.
		d.few = min(fewStates, units/charsPerNewState)
	}
}

// dead reports whether no match can come from the state.
func (d *dfa) dead(id int) bool {
	st := &d.states[id]
	return !st.searching && len(st.threads) == 0
}

// bounded keeps the states within their bound, and reports false if the search is to give up.
// The characters read so far by a search are counted in steps until it ends.
func (d *dfa) bounded(id, steps *int) bool {
	switch {
	case d.scanned+*steps+d.forgiven < len(d.states)*charsPerNewState:
		return false
	case len(d.states) > maxStates:
		*steps = 0
		return d.restart(id)
	}
	return true
}

// matchStart returns where the match that ends at end starts at the earliest, no earlier than from, and where it
// stopped reading, which is -1 if a start before from could have been found. It returns false if it gave up.
func matchStart[M mode, T Unit](machine *dfa, s []T, from, end int) (int, int, bool) {
	kind := uint8(kindEdge)
	if end < len(s) {
		r, _ := next[M](s, end)
		kind = machine.classes[machine.classOf(r)].kind
	}
	machine.begin(len(s) - from)
	machine.shorts, machine.hold, machine.holdLen = 0, len(s), holdUnits
	machine.counted = end
	id := machine.start(kind, false)
	start, steps := -1, 0
	for pos := end; ; {
		class, w := endClass, 0
		if pos > 0 {
			var r rune
			r, w = prev[M](s, pos)
			class = machine.classOf(r)
		}
		var flags int
		if id, flags = machine.step(id, class); flags&stepMatched != 0 {
			start = pos
		}
		if w == 0 || pos <= from || flags&stepDead != 0 {
			machine.scanned += steps
			return start, stopped(pos, w, flags), true
		}
		steps++
		// Avoids keeping count of the states while they are few, the inherited ones left out.
		if len(machine.states)-machine.inherited > machine.few && !machine.bounded(&id, &steps) {
			return 0, 0, false
		}
		// Avoids skipping in text where the skips are short, as taking the steps is cheaper there.
		if pos -= w; pos <= machine.hold {
			pos, id, start, steps = skipBack[M](machine, s, from, pos, id, start, steps)
		}
	}
}

// stopped returns where reading back stopped at pos, or -1 if it could have gone on.
func stopped(pos, width, flags int) int {
	if width > 0 && flags&stepDead == 0 {
		return -1
	}
	return pos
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
	start, end, ok := dfaFind[M](p, m, s, from)
	if !ok || start < 0 {
		return false, ok
	}
	return capture[M](p, m, s, start, end), true
}

// dfaFind returns where the leftmost match at from or later starts and ends, with -1 if there is none, and false if
// the DFAs gave up, which keeps them from being asked again for the text.
func dfaFind[M mode, T Unit](p *Code, m *Machine, s []T, from int) (int, int, bool) {
	next := &m.learned.oracle
	if next.failed {
		return 0, 0, false
	}
	// Avoids reading the text again for a match that the DFAs have already found.
	if next.known && from >= next.from && (next.at < 0 || from <= next.at) {
		return next.at, next.end, true
	}
	if !m.made(p) {
		return 0, 0, false
	}
	m.useCheckpoint(m.dfas[0], m.dfas[1])
	end, ok := len(s), true
	// Avoids reading forward for where a match ends, as it ends at the end of the text.
	if !p.EndAnchored {
		end, _, ok = matchEnd[M](m.dfas[0], s, from, true)
	}
	start := -1
	if ok && end >= 0 {
		start, _, ok = matchStart[M](m.dfas[1], s, from, end)
		// There is no match if none ends at the end of the text.
		if p.EndAnchored && ok && start < 0 {
			end = -1
		} else {
			ok = ok && start >= 0
		}
	}
	if !ok {
		next.failed = true
		return 0, 0, false
	}
	next.known, next.from, next.at, next.end = true, from, start, end
	return start, end, true
}

// made makes the DFAs on first use, and reports false if they cannot be, which keeps them from being asked again.
func (m *Machine) made(p *Code) bool {
	if m.dfas[0] == nil {
		reversed := p.reversed()
		if reversed == nil {
			m.learned.oracle.failed = true
			return false
		}
		m.dfas[0], m.dfas[1] = newDFA(p, false), newDFA(reversed, true)
	}
	return true
}

// capture fills m.caps with the match that the DFAs found from start to end.
func capture[M mode, T Unit](p *Code, m *Machine, s []T, start, end int) bool {
	if p.NumGroups == 0 {
		m.caps[0], m.caps[1] = start, end
		return true
	}
	// Avoids the table and the stack of a run where the next character tells the way at each branch.
	if one := p.passes(); one.places != nil && capturePass[M](p, one, m, s, start, end) {
		return true
	}
	// The groups come from a run at the start, which remembers failures so that it takes time in proportion to the text.
	if m.memo.on {
		return execute[M, uncounted](m, p.remembering(), s, start)
	}
	budget := m.budget
	if !m.remember(p, len(s)) {
		m.budget = budget
		return execute[M, uncounted](m, p, s, start)
	}
	matched := execute[M, uncounted](m, p.remembering(), s, start)
	// Keeps the runs that follow from the table, which is slower than backtracking when that is cheap.
	m.memo.on, m.budget = false, budget
	return matched
}

// oracle is the next match that the DFAs found, which answers the runs at the starts up to it.
type oracle struct {
	on, failed bool
	tries      int // Runs made so far in the text.
	backtracks int // Backtracks of those runs.
	last       int // Backtracks of the last of them.
	// What the last runs made on average, times 1<<recentShift. Each run takes one part in 1<<recentShift of it.
	recent  int
	known   bool // From, at and end hold a match that was looked for.
	from    int  // Where the DFAs began to look.
	at, end int  // The match, or -1 if there is none.
}

// note counts a run with its backtracks, and has the DFAs answer the runs that follow if the runs take long.
func (next *oracle) note(p *Code, backtracks int) {
	next.tries++
	next.backtracks += backtracks
	next.last = backtracks
	next.recent += backtracks - next.recent>>recentShift
	// A run that tries each branch about once makes as many backtracks as there are branches, which is not long.
	if p.DFA && !next.failed && next.backtracks > heavyRuns && next.backtracks > next.tries*(heavyRun+p.Splits) {
		next.on = true
	}
}

// ask answers a run at start from the match that the DFAs find next, and reports false in the second result if they
// gave up.
func ask[M mode, T Unit](p *Code, m *Machine, s []T, start int) (bool, bool) {
	at, end, ok := dfaFind[M](p, m, s, start)
	if !ok {
		m.learned.oracle.on = false
		return false, false
	}
	if start != at {
		return false, true
	}
	return capture[M](p, m, s, at, end), true
}
