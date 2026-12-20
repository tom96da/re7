// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"unicode"
	"unicode/utf8"

	"github.com/tom96da/re7/internal/ast"
)

const unset = -1

type frameKind uint8

const (
	frameBranch frameKind = iota // Resume at pc a, position b.
	frameCap                     // Restore capture slot a to b.
	frameReg                     // Restore register a to b.
)

type frame struct {
	kind frameKind
	a, b int
}

// Machine holds the working state of a match. It is reused between matches so that matching does not
// allocate. One Machine serves one match at a time.
type Machine struct {
	caps  []int
	regs  []int
	stack []frame
	memo  memo
	// Avoids moving the fields after these two.
	part       int32 // Where the next run begins in the program, if not at its first instruction.
	stretching bool  // The search has stretches, which the next one clears.
	budget     int   // Backtracks left before failures are remembered.
	retry      bool  // The last run stopped as the allowance was used up, or as its stack got deep.
	literals   lookout
	dfas       [3]*dfa // Forward, backward, and backward over what comes before the Pivot, made on first use.
	// Avoids emptying the two apart at each search, and so a start of a search that is not inlined.
	learned learned
	// Avoids emptying at each search what only a search of a literal and one of the first characters fill, which know
	// the text that they were made for.
	bytes     byteChoice
	fold      foldChoice
	longest   bool // A search finds the longest of the leftmost matches.
	target    int  // Where a match must end, or anyEnd, or widest for a run that looks for the farthest end.
	farthest  int  // The farthest end that a run with the target widest has reached.
	allowance int  // Backtracks left for all the longest runs in the text.
	// What few searches use comes last, which avoids moving the fields that every search uses.
	stretches  []stretch // For each register of an OpCount, what it last read of the text, made once needed.
	loops      loopMemo
	viability  viability
	checkpoint func() // Called now and then by a search, and a panic of it stops the search.
	left       int    // Steps left before checkpoint is called.
	placesEnd  int    // Where the characters of the places end, for a run that begins after them, or 0.
	setup      int32  // The instruction after the last save or assertion that a run begun after the places goes through.
	handed     bool   // The last run stopped as its stack got deep, to be handed to the DFAs.
	gaveUp     bool   // The DFAs gave up on a handed run, so no later run is, for as long as the machine lasts.
}

// learned is what a search has found out about the text, which the next text empties.
type learned struct {
	oracle oracle
	trial  trial
}

const (
	anyEnd = -1
	widest = -2
)

func NewMachine(p *Code) *Machine {
	return &Machine{
		caps:   make([]int, SlotsPerGroup*(p.NumGroups+1)),
		regs:   make([]int, p.NumRegs),
		target: anyEnd,
	}
}

// Caps returns the capture positions of the last successful Exec as start and end pairs, with -1 for a
// group that did not take part. The slice is valid until the next Exec.
func (m *Machine) Caps() []int { return m.caps }

// Exec looks for the leftmost match in s that starts at from or later, whose positions are then in m.Caps().
// A from outside s finds nothing.
func Exec[T Unit](p *Code, m *Machine, s []T, from int) bool {
	m.begin(p, len(s))
	// Latin-1 has no character that is two code units.
	if p.CodeUnits && !isLatin1[T]() {
		return search[codeUnits](p, m, s, from)
	}
	return search[codePoints](p, m, s, from)
}

// checkpointEvery is how many steps of a search go between two calls of its checkpoint.
const checkpointEvery = 4096

// count counts a step of a search, and calls checkpoint when checkpointEvery of them have been taken.
func (m *Machine) count() {
	m.left--
	if m.left <= 0 {
		m.left = checkpointEvery
		m.checkpoint()
	}
}

// ExecAt looks for a match in s that starts at pos and nowhere else, whose positions are then in m.Caps().
// A pos outside s finds nothing.
func ExecAt[T Unit](p *Code, m *Machine, s []T, pos int) bool {
	if pos < 0 || pos > len(s) {
		return false
	}
	m.begin(p, len(s))
	m.reset()
	// Latin-1 has no character that is two code units.
	if p.CodeUnits && !isLatin1[T]() {
		return run[codeUnits](m, p, s, pos)
	}
	return run[codePoints](m, p, s, pos)
}

func (m *Machine) reset() {
	for i := range m.caps {
		m.caps[i] = unset
	}
	for i := range m.regs {
		m.regs[i] = unset
	}
}

func search[M mode, T Unit](p *Code, m *Machine, s []T, from int) bool {
	// Avoids a search in text too short for a match.
	if from < 0 || len(s)-from < p.MinLength {
		return false
	}
	if m.longest {
		return searchLongest[M](p, m, s, from)
	}
	m.reset()
	switch p.Find {
	case FindAnchored:
		// Avoids a try at each position of a match that can start only at the first.
		return searchAnchored[M](p, m, s, from)
	case FindEndAnchored:
		return searchEndAnchored[M](p, m, s, from)
	case FindFolded:
		// Avoids a try at each position by looking for the first units of one of the first characters.
		return searchFolded[M](p, m, s, from)
	case FindInner:
		// Avoids a try at each position by looking for a literal that comes after where a match starts.
		return searchInner[M](p, m, s, from)
	case FindPivot:
		// Avoids a try at each position by looking for a literal and reading back from it to where a match starts.
		if found, ok := searchPivot[M](p, m, s, from); ok {
			return found
		}
		// Avoids a try at each position where there is no literal to look for, by the first units of one of the first
		// characters.
		if p.Folded {
			return searchFolded[M](p, m, s, from)
		}
	case FindLiterals:
		// Avoids a try at each position by looking for all the literals that a match can start with at once.
		if found, ok := searchLiterals[M](p, m, s, from); ok {
			return found
		}
	case FindPrefix:
		// Avoids a check at each position.
		return searchPrefixed[M](p, m, s, from)
	case FindScan:
	}
	return searchScan[M](p, m, s, from)
}

func searchScan[M mode, T Unit](p *Code, m *Machine, s []T, from int) bool {
	// Avoids a try at each position when what every match contains is not there.
	if p.Required != "" && !has(m, p, s, from) {
		return false
	}
	if p.Jumps {
		return searchFirst[M](p, m, s, from)
	}
	return searchPositions[M](p, m, s, from)
}

func searchAnchored[M mode, T Unit](p *Code, m *Machine, s []T, from int) bool {
	// Avoids the cost of a try for a short text that lacks what every match contains.
	if p.Required != "" && len(s)-from <= shortText && !has(m, p, s, from) {
		return false
	}
	return from == 0 && run[M](m, p, s, 0)
}

func searchPositions[M mode, T Unit](p *Code, m *Machine, s []T, from int) bool {
	for pos, tries := from, 0; ; tries++ {
		// Avoids trying each position once a few have not matched.
		if p.DFA && tries == dfaAfter {
			if found, ok := searchDFA[M](p, m, s, pos); ok {
				return found
			}
		}
		if run[M](m, p, s, pos) {
			return true
		}
		if pos >= len(s) {
			return false
		}
		_, w := next[M](s, pos)
		pos += w
	}
}

// dfaRunBudget is how many backtracks a run makes at most before the DFAs take over.
const dfaRunBudget = 1 << 14

// deepStack is how many frames a run has when it is handed to the DFAs. A program that they run pushes its frames one
// at a time, so a run cannot pass it by.
const deepStack = 1 << 14

// dfasTakeOver reports whether the DFAs answer a run alone, as they do for a leftmost-first match of a pattern with no
// groups.
func (m *Machine) dfasTakeOver(p *Code) bool {
	return m.target == anyEnd && p.NumGroups == 0 && p.DFA && !m.learned.oracle.failed && !m.gaveUp
}

// A run of a program that can backtrack in proportion to the square of the text makes at most crowdedPerUnit
// backtracks for each unit left and crowdedBase more before the DFAs take over.
const (
	crowdedPerUnit = 2
	crowdedBase    = 64
)

// Avoids backtracking once the runs in a text have made so many backtracks each, and in all, after which the DFAs
// answer the runs.
const (
	heavyRun  = 32
	heavyRuns = 4096
)

// shortText is the length of a text that is looked through for what every match contains before a try at one position.
const shortText = 256

func has[T Unit](m *Machine, p *Code, s []T, from int) bool {
	at, _ := indexOf(m, p.Required, &p.encoded, s, from)
	return at >= 0
}

// run tries to match at start. A failed run leaves m.caps as it found them.
func run[M mode, T Unit](m *Machine, p *Code, s []T, start int) bool {
	if m.checkpoint != nil {
		m.count()
	}
	// Avoids a try where the text left is too short for a match.
	if len(s)-start < p.MinLength {
		return false
	}
	// Avoids the stack of a run where the next character tells the way at each branch. A program without groups is left
	// to the stack, which runs it faster.
	if p.NumGroups > 0 && p.DFA && m.target == anyEnd {
		if one := p.passes(); one.places != nil {
			if matched, ok := passAt[M](p, one, m, s, start); ok {
				return matched
			}
		}
	}
	// Avoids counting backtracks for a program that cannot take long to fail.
	if !p.Counted {
		return execute[M, uncounted](m, p, s, start)
	}
	return runCounted[M](m, p, s, start)
}

func runCounted[M mode, T Unit](m *Machine, p *Code, s []T, start int) bool {
	if m.learned.oracle.on {
		if matched, ok := ask[M](p, m, s, start); ok {
			return matched
		}
	}
	if m.memo.on {
		return runRemembering[M](m, p, s, start)
	}
	matched := runBounded[M](m, p, s, start)
	if matched || !m.retry {
		return matched
	}
	m.retry = false
	return runSpent[M](m, p, s, start)
}

// runRemembering runs at start on the program that remembers failures, and gives the memory up if it does not pay.
func runRemembering[M mode, T Unit](m *Machine, p *Code, s []T, start int) bool {
	matched := execute[M, uncounted](m, p.remembering(), s, start)
	if !matched && m.target == anyEnd {
		m.judge(p, start, len(s))
	}
	return matched
}

// runSpent goes on with a run that used up its allowance or went deep.
func runSpent[M mode, T Unit](m *Machine, p *Code, s []T, start int) bool {
	// A search that used up its allowance, or went deep, asks the DFAs from now on, or goes again from the same start and
	// remembers failures.
	handed := m.handed
	m.handed = false
	if p.DFA && !m.learned.oracle.failed {
		m.learned.oracle.on = true
		if matched, ok := ask[M](p, m, s, start); ok {
			return matched
		}
	}
	m.gaveUp = m.gaveUp || handed
	// A run that stopped at its own bound, or went deep, goes on with what the search has left, once the DFAs gave up.
	for m.budget > 0 || m.grant(p, start, len(s)) {
		if matched := runBounded[M](m, p, s, start); matched || !m.retry {
			return matched
		}
		m.retry = false
	}
	if m.remember(p, len(s)) {
		m.open(p, start, len(s))
		return runRemembering[M](m, p, s, start)
	}
	return execute[M, uncounted](m, p, s, start)
}

// runBounded runs at start with the backtracks counted, and notes how many it made.
func runBounded[M mode, T Unit](m *Machine, p *Code, s []T, start int) bool {
	allowed, guessed := m.budget, false
	// Avoids a long run when the DFAs can take over, as they take time in proportion to the text.
	if p.DFA && !m.learned.oracle.failed {
		allowed = min(allowed, dfaRunBudget)
		// Avoids a run that goes on backtracking where the DFAs would take time in proportion to the text, as in a
		// crowded program, or in one not yet asked whether it is.
		if state := p.crowding.Load(); state != spacious {
			short := crowdedPerUnit*(len(s)-start) + crowdedBase
			guessed = state == unasked && short < allowed
			allowed = min(allowed, short)
		}
	}
	rest := m.budget - allowed
	m.budget = allowed
	var matched bool
	// Avoids the check of the depth in the runs that the DFAs cannot take over.
	if m.dfasTakeOver(p) {
		matched = execute[M, handing](m, p, s, start)
	} else {
		matched = execute[M, counted](m, p, s, start)
	}
	m.learned.oracle.note(p, allowed-m.budget)
	m.budget += rest
	// A run cut short on the guess goes again with the usual allowance, once the program is found not to be crowded.
	if guessed && m.retry && !m.handed && !p.isCrowded() {
		m.retry = false
		return runBounded[M](m, p, s, start)
	}
	return matched
}

// execute tries to match at start. Within such a try, it runs instead the part of the program that the machine is
// set to, on the frames above those of the try.
//
//nolint:cyclop,funlen,gocognit // one switch over the opcodes keeps dispatch in one place
func execute[M mode, B budgeting, T Unit](m *Machine, p *Code, s []T, start int) bool {
	// Avoids reading the first instruction from the machine for a try at a start, which most runs are.
	pc, pos := 0, start
	if m.part == 0 {
		m.stack = m.stack[:0]
		// The marks of a run that failed are failures, which stay.
		m.memo.marked = m.memo.marked[:0]
	} else if m.placesEnd == 0 {
		pc, m.part = int(m.part), 0
	} else {
		pc, pos = enterTail[M](m, p, s, start)
	}
	for {
		// Avoids copying the instruction at each step.
		inst := &p.Insts[pc]
		ok := true
		switch inst.Op {
		case OpRune:
			r, w := next[M](s, pos)
			ok = w > 0 && r == inst.Rune
			pos += w
			pc++
		case OpRuneFold:
			r, w := next[M](s, pos)
			ok = w > 0 && foldEqual(r, inst.Rune)
			pos += w
			pc++
		case OpAny:
			_, w := next[M](s, pos)
			ok = w > 0
			pos += w
			pc++
		case OpClass:
			r, w := next[M](s, pos)
			ok = w > 0 && p.Sets[inst.Arg].Contains(r)
			pos += w
			pc++
		case OpSplit:
			if m.checkpoint != nil {
				m.count()
			}
			// Avoids a stack that grows with the text where the DFAs answer alone, as a run counts only its backtracks.
			if handsOver[B]() && len(m.stack) == deepStack {
				m.unwind()
				m.retry, m.handed = true, true
				return false
			}
			m.stack = append(m.stack, frame{frameBranch, inst.Alt, pos})
			pc = inst.Out
		case OpMark:
			m.memo.mark(pos)
			ok = false
		case OpSplitMemo:
			if ok = m.enter(p, inst, pos); ok {
				m.stack = append(m.stack, frame{frameBranch, inst.Alt, pos})
				pc = inst.Out
			}
		case OpRecord:
			m.record(p, pc, pos)
			ok = false
		case OpSplitKeyed:
			if ok = m.enterKeyed(p, inst, pos); ok {
				m.stack = append(m.stack, frame{frameBranch, inst.Alt, pos})
				pc = inst.Out
			}
		case OpMarkKeyed:
			m.markKeyed(p, inst, pos)
			ok = false
		case OpJmp:
			pc = inst.Out
		case OpSave:
			m.setCap(inst.Arg, pos)
			pc++
		case OpAssert:
			ok = check[M](inst.Assert, &p.Sets[inst.Arg], s, pos)
			pc++
		case OpNeed:
			ok = len(s)-pos >= inst.Arg
			pc++
		case OpResetCaps:
			for slot := inst.Arg; slot < inst.Arg2; slot++ {
				m.setCap(slot, unset)
			}
			pc++
		case OpLoopMark:
			m.stack = append(m.stack, frame{frameReg, inst.Arg, m.regs[inst.Arg]})
			m.regs[inst.Arg] = pos
			pc++
		case OpLoopCheck:
			ok = pos != m.regs[inst.Arg]
			pc++
		case OpMatch:
			if m.accepts(pos) {
				return true
			}
			ok = false
		case OpBackref, OpBackrefFold:
			pos, ok = matchAgain[M](p, inst, m.caps, s, pos)
			pc++
		case OpLook, OpLookEnd, OpNot, OpNotEnd:
			pc, pos, ok = m.look(inst, pc, pos)
		case OpBack:
			pos, ok = behind[M](p, &p.Insts[pc+1], m.caps, s, pos)
			pc += BackInsts
		case OpCount, OpFewer, OpMore, OpLoop, OpLoopHead, OpLoopNext:
			pc, pos, ok = repeat[M](m, p, inst, pc, s, pos)
		case OpLoopViable, OpLoopNextViable:
			pc, pos, ok = viableLoop[M](m, p, inst, pc, s, pos)
		case OpStop, OpLevel:
			return false
		}
		if !ok {
			if m.checkpoint != nil {
				m.count()
			}
			if counts[B]() && m.spent() {
				m.unwind()
				m.retry = true
				return false
			}
			var more bool
			if pc, pos, more = m.backtrack(); !more {
				return false
			}
		}
	}
}

// enterTail begins a run at start, where the search has tested the places, and returns the instruction and the
// position to go on from.
func enterTail[M mode, T Unit](m *Machine, p *Code, s []T, start int) (int, int) {
	m.stack = m.stack[:0]
	m.memo.marked = m.memo.marked[:0]
	tail, end, setup := int(m.part), m.placesEnd, int(m.setup)
	m.part, m.placesEnd, m.setup = 0, 0, 0
	pos := start
	for pc := range setup {
		switch inst := &p.Insts[pc]; inst.Op { //nolint:exhaustive // the others take a character
		case OpSave:
			m.setCap(inst.Arg, pos)
		case OpAssert:
			// The run fails at the assertion, as it would from the start.
			if !check[M](inst.Assert, &p.Sets[inst.Arg], s, pos) {
				return pc, pos
			}
		default:
			_, w := next[M](s, pos)
			pos += w
		}
	}
	return tail, end
}

// accepts reports whether a run ends with a match at pos.
func (m *Machine) accepts(pos int) bool {
	if m.target == anyEnd || m.target == pos {
		if m.memo.on && m.memo.once {
			m.forget()
		}
		return true
	}
	if m.target == widest {
		m.farthest = max(m.farthest, pos)
	}
	return false
}

func (m *Machine) setCap(slot, pos int) {
	// Avoids a frame for a slot that does not change.
	if m.caps[slot] == pos {
		return
	}
	m.stack = append(m.stack, frame{frameCap, slot, m.caps[slot]})
	m.caps[slot] = pos
}

// backtrack undoes changes back to the most recent branch and returns where to resume.
func (m *Machine) backtrack() (int, int, bool) {
	for len(m.stack) > 0 {
		top := m.stack[len(m.stack)-1]
		m.stack = m.stack[:len(m.stack)-1]
		switch top.kind {
		case frameBranch:
			return top.a, top.b, true
		case frameCap:
			m.caps[top.a] = top.b
		case frameReg:
			m.regs[top.a] = top.b
		}
	}
	return 0, 0, false
}

func check[M mode, T Unit](a ast.Assertion, terminators *Set, s []T, pos int) bool {
	switch a {
	case ast.AssertBeginText:
		return pos == 0
	case ast.AssertEndText:
		return pos == len(s)
	case ast.AssertBeginLine:
		if pos == 0 {
			return true
		}
		// Avoids a call to decode ASCII.
		if r := rune(s[pos-1]); 0 <= r && r < utf8.RuneSelf {
			return terminators.Contains(r)
		}
		return terminators.Contains(last(s, pos))
	case ast.AssertEndLine:
		r, w := next[M](s, pos)
		return w == 0 || terminators.Contains(r)
	case ast.AssertWordBoundary:
		return wordBefore(s, pos) != wordAfter(s, pos)
	case ast.AssertNotWordBoundary:
		return wordBefore(s, pos) == wordAfter(s, pos)
	case ast.AssertFoldedWordBoundary:
		return foldedWordBefore(s, pos) != foldedWordAfter[M](s, pos)
	case ast.AssertNotFoldedWordBoundary:
		return foldedWordBefore(s, pos) == foldedWordAfter[M](s, pos)
	}
	return false
}

// A variant of a word character may take several units.
func foldedWordBefore[T Unit](s []T, pos int) bool { return pos > 0 && isFoldedWord(last(s, pos)) }

func foldedWordAfter[M mode, T Unit](s []T, pos int) bool {
	r, width := next[M](s, pos)
	return width > 0 && isFoldedWord(r)
}

func isFoldedWord(r rune) bool {
	if isWord(r) {
		return true
	}
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		if isWord(f) {
			return true
		}
	}
	return false
}

func isWord(c rune) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// Avoids decoding, as every word character is one unit.
func wordBefore[T Unit](s []T, pos int) bool { return pos > 0 && isWord(value(s[pos-1])) }

func wordAfter[T Unit](s []T, pos int) bool { return pos < len(s) && isWord(value(s[pos])) }
