// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package compile

import (
	"math"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/engine"
)

// countable tells whether n holds a repetition that can be counted instead of written out.
func (c *compiler) countable(n *ast.Node) bool {
	return c.countAbove != unrolled && (n.Lo > 1 || n.Hi > 1)
}

// counts tells whether n is to be counted where it is.
func (c *compiler) counts(n *ast.Node) bool {
	if !c.countable(n) {
		return false
	}
	// Where the rules are those of Go's regexp, a loop that can match nothing guards each of its branches, and a count
	// would make the iterations share one guard.
	if !c.rules.RejectEmptyIterations && (c.emptyLoops > 0 || nullable(n.Subs[0])) {
		return false
	}
	// Keeps a count from taking exponential time on a body that can match one text in many ways, as the failures
	// inside a count are not remembered.
	if ambiguous(n.Subs[0]) {
		return false
	}
	written, _ := c.writtenSize(n)
	return written > c.countAbove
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
		return c.star(sub, n.Lazy)
	default:
		if err := c.loop(sub, n.Lo-1, n.Lo-1, false); err != nil {
			return err
		}
		return c.plus(sub, n.Lazy)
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
	check := c.rules.RejectEmptyIterations && high != low && nullable(sub)
	reg := c.register()
	if check {
		c.register()
	}
	c.emit(engine.Inst{Op: engine.OpLoop, Arg: reg, Arg2: low})
	head := c.emit(engine.Inst{Op: engine.OpLoopHead, Arg: reg, Arg2: high})
	c.counting++
	defer func() { c.counting-- }()
	next := engine.Inst{Op: engine.OpLoopNext, Arg: reg, Out: head}
	if check {
		c.emit(engine.Inst{Op: engine.OpLoopMark, Arg: reg + 1})
		next.Arg2 = 1
	}
	if err := c.iteration(sub); err != nil {
		return err
	}
	c.emit(next)
	c.branch(head, c.pc(), lazy)
	return nil
}

// least returns how many instructions n is written out to at the fewest, and no more than maxInsts.
func least(n *ast.Node) int {
	total := 0
	switch n.Kind { //nolint:exhaustive // what is not read here can be written out to nothing
	case ast.KindRune, ast.KindAny, ast.KindClass, ast.KindAssert, ast.KindBackref:
		total = 1
	case ast.KindConcat:
		for _, sub := range n.Subs {
			total = min(total+least(sub), maxInsts)
		}
	case ast.KindAlt:
		total = maxInsts
		for _, sub := range n.Subs {
			total = min(total, least(sub))
		}
	case ast.KindGroup, ast.KindLook:
		total = least(n.Subs[0])
	case ast.KindRepeat:
		if n.Hi == 0 {
			break
		}
		body := least(n.Subs[0])
		total = times(n.Lo, body)
		// Each iteration past the least count has a branch, even with a body of nothing.
		if n.Hi > n.Lo {
			total = min(total+times(n.Hi-n.Lo, body+1), maxInsts)
		}
	}
	return total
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
