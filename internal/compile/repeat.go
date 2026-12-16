// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package compile

import (
	"slices"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/engine"
)

func (c *compiler) repeat(n *ast.Node) error {
	c.repeats++
	err := c.repetition(n)
	c.repeats--
	return err
}

func (c *compiler) repetition(n *ast.Node) error {
	sub := n.Subs[0]
	if c.counts(n) {
		return c.counted(n)
	}
	switch {
	case n.Hi >= 0:
		return c.bounded(sub, n.Lo, n.Hi, n.Lazy)
	case c.rules.RejectEmptyIterations:
		if err := c.copies(sub, n.Lo); err != nil {
			return err
		}
		return c.star(sub, n.Lazy, n.Lo > 0)
	case n.Lo == 0 && !nullable(sub):
		return c.star(sub, n.Lazy, false)
	case n.Lo == 0:
		// A star would lose the one empty pass.
		c.emptyLoops++
		defer func() { c.emptyLoops-- }()
		skip := c.split()
		if err := c.plus(sub, n.Lazy, false); err != nil {
			return err
		}
		c.branch(skip, c.pc(), n.Lazy)
		return nil
	default:
		if err := c.copies(sub, n.Lo-1); err != nil {
			return err
		}
		return c.plus(sub, n.Lazy, n.Lo > 1)
	}
}

func (c *compiler) repeatSize(n *ast.Node) int {
	written, body := c.writtenSize(n)
	if c.countable(n) && c.countsWritten(n, written) {
		c.someCounted = true
		return body + engine.CountInsts + branchInsts
	}
	return written
}

// writtenSize returns the size of n written out, and the size of one iteration.
func (c *compiler) writtenSize(n *ast.Node) (int, int) {
	c.copied = c.copied || n.Lo > 1 || n.Hi > 1
	body := c.size(n.Subs[0])
	if first, end := groupSlots(n.Subs[0]); c.rules.ResetCaptures && first < end {
		body++
	}
	guard := 0
	if c.rules.RejectEmptyIterations && nullable(n.Subs[0]) {
		guard = guardInsts
	}
	required := times(n.Lo, body)
	switch {
	case n.Hi >= 0:
		return required + times(n.Hi-n.Lo, body+guard+1), body + guard
	case !c.rules.RejectEmptyIterations && n.Lo > 0:
		return required + 1, body + guard
	default:
		return required + body + guard + branchInsts, body + guard
	}
}

func (c *compiler) copies(sub *ast.Node, count int) error {
	outer := c.again
	for i := range count {
		if i > 0 {
			c.again = outer + 1
		}
		start := c.pc()
		if err := c.iteration(sub); err != nil {
			return err
		}
		if c.pc() == start {
			// Copies of nothing never reach the limit on instructions.
			break
		}
	}
	c.again = outer
	return nil
}

// emitBody emits a body of a repetition. The branches of a body that was emitted before are not counted again.
func (c *compiler) emitBody(again bool, sub *ast.Node, emit func(*ast.Node) error) error {
	if !again {
		return emit(sub)
	}
	outer := c.again
	c.again = outer + 1
	err := emit(sub)
	c.again = outer
	return err
}

func (c *compiler) bounded(sub *ast.Node, low, high int, lazy bool) error {
	if err := c.copies(sub, low); err != nil {
		return err
	}
	var splits []int
	outer := c.again
	for i := range high - low {
		// The choice to go on is one branch of the pattern, however many copies make it.
		if i > 0 {
			c.again = outer + 1
		}
		splits = append(splits, c.split())
		if low > 0 {
			c.again = outer + 1
		}
		if err := c.guarded(sub); err != nil {
			return err
		}
	}
	c.again = outer
	for _, split := range splits {
		c.branch(split, c.pc(), lazy)
	}
	return nil
}

// star emits a loop of sub, of which copied tells whether copies come before it.
func (c *compiler) star(sub *ast.Node, lazy, copied bool) error {
	loop := c.pc()
	split := c.split()
	if err := c.emitBody(copied, sub, c.guarded); err != nil {
		return err
	}
	c.emit(engine.Inst{Op: engine.OpJmp, Out: loop})
	c.branch(split, c.pc(), lazy)
	return nil
}

// plus emits sub and a branch back to it, of which copied tells whether copies come before it.
func (c *compiler) plus(sub *ast.Node, lazy, copied bool) error {
	if nullable(sub) {
		c.emptyLoops++
		defer func() { c.emptyLoops-- }()
	}
	body := c.pc()
	if err := c.emitBody(copied, sub, c.iteration); err != nil {
		return err
	}
	split := c.split()
	again, exit := body, c.pc()
	if lazy {
		again, exit = exit, again
	}
	c.code.Insts[split].Out, c.code.Insts[split].Alt = again, exit
	return nil
}

func (c *compiler) split() int {
	// Guarding only the loop head gives other captures than Go's regexp.
	if !c.rules.RejectEmptyIterations && c.emptyLoops > 0 {
		reg := c.register()
		c.emit(engine.Inst{Op: engine.OpLoopCheck, Arg: reg})
		c.emit(engine.Inst{Op: engine.OpLoopMark, Arg: reg})
	}
	c.branched()
	return c.emit(engine.Inst{Op: engine.OpSplit, Arg2: c.remembered(c.memory), Within: c.within})
}

// branched counts a branch of the pattern, which a copy of a body that was emitted before does not have again.
func (c *compiler) branched() {
	if c.again == 0 {
		c.code.Branches++
	}
}

// remembered returns memory for a branch here whose failures can be remembered, and otherwise Unremembered.
func (c *compiler) remembered(memory int) int {
	// Avoids remembering failures of a branch read from right to left. An iteration there can come back to where it began.
	// A branch that is taken only once at a position would be taken at one count of a loop and skipped at the others.
	if c.backward || c.counting > 0 && !c.rules.RejectEmptyIterations {
		return engine.Unremembered
	}
	return memory
}

// branch makes the split choose between the code that follows it and exit.
func (c *compiler) branch(split, exit int, lazy bool) {
	body := split + 1
	if lazy {
		body, exit = exit, body
	}
	c.code.Insts[split].Out, c.code.Insts[split].Alt = body, exit
}

func (c *compiler) register() int {
	c.code.NumRegs++
	return int(c.code.NumRegs) - 1
}

func (c *compiler) iteration(sub *ast.Node) error {
	if first, end := groupSlots(sub); c.rules.ResetCaptures && first < end {
		c.emit(engine.Inst{Op: engine.OpResetCaps, Arg: first, Arg2: end})
	}
	return c.node(sub)
}

// guarded emits an iteration that fails when it matches the empty string, where the rules reject that.
func (c *compiler) guarded(sub *ast.Node) error {
	// Avoids the registers for a body that cannot match the empty string, as they keep a program from running as a DFA.
	if c.rules.RejectEmptyIterations && nullable(sub) {
		return c.checked(sub)
	}
	return c.iteration(sub)
}

// checked emits an iteration that fails when it matches the empty string.
func (c *compiler) checked(sub *ast.Node) error {
	reg := c.register()
	within := c.within
	c.within = c.mark(reg)
	defer func() { c.within = within }()
	if err := c.iteration(sub); err != nil {
		return err
	}
	c.emit(engine.Inst{Op: engine.OpLoopCheck, Arg: reg})
	return nil
}

// mark emits an OpLoopMark that begins an iteration in register reg, and returns where it is.
func (c *compiler) mark(reg int) int32 {
	return int32(c.emit(engine.Inst{Op: engine.OpLoopMark, Arg: reg, Within: c.within})) //nolint:gosec // below maxInsts
}

// nullable reports whether n can match the empty string.
func nullable(n *ast.Node) bool {
	switch n.Kind {
	case ast.KindEmpty, ast.KindAssert, ast.KindBackref, ast.KindLook:
		return true
	case ast.KindRune, ast.KindAny, ast.KindClass:
		return false
	case ast.KindConcat:
		return !slices.ContainsFunc(n.Subs, func(sub *ast.Node) bool { return !nullable(sub) })
	case ast.KindAlt:
		return slices.ContainsFunc(n.Subs, nullable)
	case ast.KindRepeat:
		return n.Lo == 0 || nullable(n.Subs[0])
	case ast.KindGroup:
		return nullable(n.Subs[0])
	}
	return false
}

// groupSlots returns the capture slots [first, end) used by the groups inside n.
func groupSlots(n *ast.Node) (int, int) {
	first, end := -1, -1
	var walk func(*ast.Node)
	walk = func(n *ast.Node) {
		if n.Kind == ast.KindGroup {
			if first < 0 || slotsPerGroup*n.Index < first {
				first = slotsPerGroup * n.Index
			}
			end = max(end, slotsPerGroup*(n.Index+1))
		}
		for _, sub := range n.Subs {
			walk(sub)
		}
	}
	walk(n)
	if first < 0 {
		return 0, 0
	}
	return first, end
}

// times is count*each, but no more than maxInsts.
func times(count, each int) int {
	// The product could overflow.
	if each > 0 && count > maxInsts/each {
		return maxInsts
	}
	return count * each
}
