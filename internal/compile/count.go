// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package compile

import (
	"math"
	"slices"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/engine"
)

// countable tells whether n holds a repetition that can be counted instead of written out.
func (c *compiler) countable(n *ast.Node) bool {
	return c.countAbove != unrolled && (n.Lo > 1 || n.Hi > 1)
}

// counts tells whether n is to be counted where it is.
func (c *compiler) counts(n *ast.Node) bool {
	// Avoids sizing each repetition again in a pattern whose sizing found none to count, as in most patterns.
	if !c.someCounted || !c.countable(n) {
		return false
	}
	// Where the rules are those of Go's regexp, a loop that can match nothing guards each of its branches, and a count
	// would make the iterations share one guard. The failures inside a count are not remembered there either, which
	// would give a body that can match one text in many ways exponential time.
	if !c.rules.RejectEmptyIterations && (c.emptyLoops > 0 || nullable(n.Subs[0]) || ambiguous(n.Subs[0])) {
		return false
	}
	written, _ := c.writtenSize(n)
	return c.countsWritten(n, written)
}

// countsWritten tells whether the countable n, which would be written out to written instructions, is counted.
func (c *compiler) countsWritten(n *ast.Node, written int) bool {
	if written <= c.countAbove {
		return false
	}
	sub := n.Subs[0]
	one := sub.Kind == ast.KindRune || sub.Kind == ast.KindAny || sub.Kind == ast.KindClass
	// Avoids the count for a body that takes a text in one way only, as its copies run faster. The body must take a
	// character, as a count makes up empty iterations at once. The whole pattern must take a text in one way only too,
	// as a search that comes back to copies remembers their failures less compactly than those of a count.
	return c.countAbove == 0 || one || !oneWay(sub) || nullable(sub) || !c.wholeOneWay()
}

// wholeOneWay tells whether the whole pattern takes a text in one way only, but for alternatives outside every loop.
func (c *compiler) wholeOneWay() bool {
	// Avoids reading the pattern again for each long repetition in it.
	if !c.judged {
		_, c.oneWay = openEnd(c.root, false)
		c.judged = true
	}
	return c.oneWay
}

func (c *compiler) counted(n *ast.Node) error {
	sub := n.Subs[0]
	switch {
	// Read backward, a character is taken by OpBack, which a count does not read.
	case !c.backward && (sub.Kind == ast.KindRune || sub.Kind == ast.KindAny || sub.Kind == ast.KindClass):
		return c.countOne(sub, n.Lo, n.Hi, n.Lazy)
	case n.Hi >= 0:
		return c.loop(sub, n.Lo, n.Hi, n.Lazy)
	case c.rules.RejectEmptyIterations:
		if err := c.loop(sub, n.Lo, n.Lo, false); err != nil {
			return err
		}
		return c.star(sub, n.Lazy, true)
	default:
		if err := c.loop(sub, n.Lo-1, n.Lo-1, false); err != nil {
			return err
		}
		return c.plus(sub, n.Lazy, true)
	}
}

// countOne emits a count of a body of one character.
func (c *compiler) countOne(sub *ast.Node, low, high int, lazy bool) error {
	c.emit(engine.Inst{Op: engine.OpCount, Arg: low, Arg2: high, Out: c.register()})
	if err := c.node(sub); err != nil {
		return err
	}
	op := engine.OpFewer
	if lazy {
		op = engine.OpMore
	}
	c.emit(engine.Inst{Op: op})
	return nil
}

// loop emits a body that a register counts the iterations of.
func (c *compiler) loop(sub *ast.Node, low, high int, lazy bool) error {
	empty := c.emptyIterations(sub, low, high)
	reg := c.register()
	if empty != 0 {
		c.register()
	}
	out := 0
	if c.backward {
		out = engine.Leftward
	}
	c.emit(engine.Inst{Op: engine.OpLoop, Arg: reg, Arg2: low, Out: out})
	head := c.emit(engine.Inst{Op: engine.OpLoopHead, Arg: reg, Arg2: high, Within: c.within})
	within, memory := c.within, c.memory
	c.within = int32(head) //nolint:gosec // below maxInsts
	c.counting++
	defer func() {
		c.within, c.memory = within, memory
		c.counting--
	}()
	split := -1
	if low != high {
		// The iterations that can follow a count can follow a smaller one too.
		c.branched()
		split = c.emit(engine.Inst{Op: engine.OpSplit, Arg2: c.remembered(engine.Monotone), Within: c.within})
	}
	c.memory = bodyMemory(sub, low)
	body := c.pc()
	if empty != 0 {
		c.within = c.mark(reg + 1)
	}
	if err := c.iteration(sub); err != nil {
		return err
	}
	if c.positional(body) {
		c.code.Insts[head-1].Alt = 1
	}
	c.emit(engine.Inst{Op: engine.OpLoopNext, Arg: reg, Arg2: empty, Out: head})
	c.code.Insts[head].Out, c.code.Insts[head].Alt = body, c.pc()
	if split >= 0 {
		c.branch(split, c.pc(), lazy)
	}
	return nil
}

// bodyMemory returns how the branches in the body of a counted loop with the least count low remember failures.
func bodyMemory(sub *ast.Node, low int) int {
	switch {
	case !ambiguous(sub):
		// No failure in a body that matches a text in one way only is met twice.
		return engine.Unremembered
	case low <= 1 || skippable(sub):
		// What can follow an iteration at a count can follow it at a smaller one too, as an iteration that matches
		// nothing makes up the least count or there is none to make up.
		return engine.Monotone
	}
	return engine.PerCount
}

// positional tells whether the counted loop whose body was just emitted from body on can find the counts that can
// match at each position.
func (c *compiler) positional(body int) bool {
	// What follows the loop must depend on the position alone, so no repetition or lookaround is around it and no back
	// reference reads a group. An iteration from a position must end in few places, so the body has no loop.
	return c.rules.RejectEmptyIterations && !c.references && !c.backward && c.repeats == 1 && c.looks == 0 &&
		c.memory > 0 && straight(c.code.Insts, body)
}

// straight tells whether the body of a counted loop, from body to the end of insts, has no loop and no count.
func straight(insts []engine.Inst, body int) bool {
	for pc := body; pc < len(insts); pc++ {
		switch inst := &insts[pc]; inst.Op { //nolint:exhaustive // the others neither loop nor count
		case engine.OpLoop, engine.OpLoopHead, engine.OpLoopNext, engine.OpCount:
			return false
		case engine.OpLoopMark:
			// The mark of the loop itself begins the body.
			if pc != body {
				return false
			}
		case engine.OpJmp:
			if inst.Out <= pc {
				return false
			}
		case engine.OpSplit:
			if inst.Out <= pc || inst.Alt <= pc {
				return false
			}
		}
	}
	return true
}

// skippable tells whether n can match the empty string whatever the text is.
func skippable(n *ast.Node) bool {
	switch n.Kind { //nolint:exhaustive // what is not read here takes a character or depends on the text
	case ast.KindEmpty:
		return true
	case ast.KindConcat:
		return !slices.ContainsFunc(n.Subs, func(sub *ast.Node) bool { return !skippable(sub) })
	case ast.KindAlt:
		return slices.ContainsFunc(n.Subs, skippable)
	case ast.KindRepeat:
		return n.Lo == 0 || skippable(n.Subs[0])
	case ast.KindGroup:
		return skippable(n.Subs[0])
	}
	return false
}

// emptyIterations returns the flags of what a counted loop does with an iteration that matches nothing.
func (c *compiler) emptyIterations(sub *ast.Node, low, high int) int {
	if !c.rules.RejectEmptyIterations {
		return 0
	}
	flags := 0
	if high != low && nullable(sub) {
		flags |= engine.EmptyFails
	}
	if low > 1 && !c.backward {
		switch {
		case !c.references && emptyLast(sub):
			// Such an iteration has failed every other way at its position, and so would each one after it up to the
			// least count. A back reference could tell those iterations apart by what the last of them captured.
			flags |= engine.EmptySkips
		case nullable(sub) && (!c.references || c.rules.ResetCaptures):
			// An iteration begins from its position alone even with a back reference, as the groups of the body are
			// cleared at each one. More iterations than the text left has units then end as fewer of them would.
			flags |= engine.EmptyLeaps
		}
	}
	return flags
}

// emptyLast tells whether n matches the empty string whatever the text is, as the last of its ways.
func emptyLast(n *ast.Node) bool {
	switch n.Kind { //nolint:exhaustive // what is not read here takes a character or depends on the text
	case ast.KindEmpty:
		return true
	case ast.KindConcat:
		return !slices.ContainsFunc(n.Subs, func(sub *ast.Node) bool { return !emptyLast(sub) })
	case ast.KindAlt:
		last := len(n.Subs) - 1
		return !slices.ContainsFunc(n.Subs[:last], nullable) && emptyLast(n.Subs[last])
	case ast.KindRepeat:
		return !n.Lazy && n.Lo == 0 && n.Hi != 0 && !nullable(n.Subs[0])
	case ast.KindGroup:
		return emptyLast(n.Subs[0])
	}
	return false
}

// least returns how many instructions n is written out to at the fewest, and no more than maxInsts.
func (c *compiler) least(n *ast.Node) int {
	total := 0
	switch n.Kind { //nolint:exhaustive // what is not read here can be written out to nothing
	case ast.KindRune, ast.KindAny, ast.KindClass, ast.KindAssert, ast.KindBackref:
		total = 1
	case ast.KindConcat:
		for _, sub := range n.Subs {
			total = min(total+c.least(sub), maxInsts)
		}
	case ast.KindAlt:
		total = maxInsts
		for _, sub := range n.Subs {
			total = min(total, c.least(sub))
		}
	case ast.KindGroup:
		total = min(slotsPerGroup+c.least(n.Subs[0]), maxInsts)
	case ast.KindLook:
		total = min(lookInsts+c.least(n.Subs[0]), maxInsts)
	case ast.KindRepeat:
		total = c.leastRepeated(n)
	}
	return total
}

func (c *compiler) leastRepeated(n *ast.Node) int {
	if n.Hi == 0 {
		return 0
	}
	sub := n.Subs[0]
	body := c.least(sub)
	if first, end := groupSlots(sub); c.rules.ResetCaptures && first < end {
		body++
	}
	total := times(n.Lo, body)
	if n.Hi <= n.Lo {
		return total
	}
	// Each iteration past the least count has a branch, even with a body of nothing.
	body++
	if c.rules.RejectEmptyIterations && nullable(sub) {
		body += guardInsts
	}
	return min(total+times(n.Hi-n.Lo, body), maxInsts)
}

// sumOf is a+b, but no more than math.MaxInt.
func sumOf(a, b int) int {
	if a > math.MaxInt-b {
		return math.MaxInt
	}
	return a + b
}

// productOf is a*b for counts and lengths, which are not negative, but no more than math.MaxInt.
func productOf(a, b int) int {
	if b > 0 && a > math.MaxInt/b {
		return math.MaxInt
	}
	return a * b
}

// setUnitsAfter gives each counted loop the fewest units that a match has after it, as the loop fails where fewer are
// left.
func setUnitsAfter(code *engine.Code) {
	// The fewest units from each instruction to the match, or to where a lookaround ends.
	fewest := make([]int, len(code.Insts)+1)
	for pc := range code.Insts {
		fewest[pc] = math.MaxInt
	}
	// A jump back, as of a loop, lets a later round lower what an earlier one found.
	for changed := true; changed; {
		changed = false
		for pc := len(code.Insts) - 1; pc >= 0; pc-- {
			if units := unitsFrom(code, fewest, pc); units < fewest[pc] {
				fewest[pc], changed = units, true
			}
		}
	}
	for pc := range code.Insts {
		if inst := &code.Insts[pc]; inst.Op == engine.OpLoop && inst.Out != engine.Leftward {
			inst.Out = 0
			if after := fewest[code.Insts[pc+1].Alt]; after != math.MaxInt {
				inst.Out = after
			}
		}
	}
}

// unitsFrom returns the fewest units from the instruction at pc on, given those from the instructions after it.
func unitsFrom(code *engine.Code, fewest []int, pc int) int {
	inst := &code.Insts[pc]
	switch inst.Op { //nolint:exhaustive // the others take nothing and go on at the next instruction
	case engine.OpMatch, engine.OpLookEnd, engine.OpNotEnd, engine.OpBack:
		// What is read leftward takes no units of the text left.
		return 0
	case engine.OpRune, engine.OpRuneFold, engine.OpAny, engine.OpClass:
		return sumOf(fewest[pc+1], 1)
	case engine.OpCount:
		return sumOf(fewest[pc+engine.CountInsts], inst.Arg)
	case engine.OpSplit, engine.OpLoopHead:
		return min(fewest[inst.Out], fewest[inst.Alt])
	case engine.OpJmp, engine.OpLoopNext, engine.OpLook, engine.OpNot:
		// A lookaround takes nothing, and what follows it is at Out.
		return fewest[inst.Out]
	}
	return fewest[pc+1]
}
