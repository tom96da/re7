// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

// Package compile turns a syntax tree into the program that the engine runs.
package compile

import (
	"errors"
	"unsafe"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/engine"
)

const (
	// The instructions around the whole pattern.
	frameInsts = 3
	// The split and the jump of an alternative or a loop.
	branchInsts = 2
	// The instructions that make an iteration fail when it matches the empty string.
	guardInsts = 2
	// The instructions at the start and the end of a lookaround.
	lookInsts = 2
)

// ErrTooLarge reports that a pattern compiles to more instructions than the engine accepts.
var ErrTooLarge = errors.New("compile: program too large")

const slotsPerGroup = engine.SlotsPerGroup

// maxInsts bounds the program size so that a counted repetition cannot exhaust memory.
// The memory is what Go's regexp allows.
const maxInsts = 128 << 20 / int(unsafe.Sizeof(engine.Inst{}))

// preallocated is how many instructions are made room for at once.
const preallocated = 1 << 16

// maxUnrolled is how many instructions a repetition is written out to at most in a pattern that counts some.
// Keeps a short repetition written out, as copies run faster than a count and let the failures in them be remembered.
const maxUnrolled = 1 << 10

// unrolled is the value of countAbove for a compiler that counts no repetition.
const unrolled = -1

type compiler struct {
	code       *engine.Code
	rules      ast.Rules
	emptyLoops int // Depth of loops with a nullable body.
	counting   int // Depth of counted loops.
	countAbove int // A repetition that would be written out to more instructions than this is counted.
	closures   map[*ast.Node][]ast.Range
	classes    map[*ast.Node]int // The set of each class compiled so far.
	copied     bool              // A repetition compiles its body more than once.
	backward   bool              // What is being compiled is read from right to left.
	risky      bool              // A repetition in the pattern can match one text in many ways.
	guard      int               // Where the innermost iteration that is checked at its end is marked, or 0.
	// The alternation that the whole pattern is, whose alternatives each check that the text left is long enough.
	top *ast.Node
}

func Compile(tree *ast.Tree, rules ast.Rules) (*engine.Code, error) {
	c := newCompiler(tree, rules, unrolled)
	size := c.size(tree.Root)
	// Avoids writing out a pattern that cannot fit, which would take long and much memory before it fails.
	if size+frameInsts <= maxInsts || least(tree.Root)+frameInsts <= maxInsts {
		code, err := c.compile(tree, size)
		if !errors.Is(err, ErrTooLarge) {
			return code, err
		}
	}
	// A pattern that does not fit written out counts its long repetitions, and then all of them.
	for _, above := range [...]int{maxUnrolled, 0} {
		c = newCompiler(tree, rules, above)
		code, err := c.compile(tree, c.size(tree.Root))
		if !errors.Is(err, ErrTooLarge) {
			return code, err
		}
	}
	return nil, ErrTooLarge
}

func newCompiler(tree *ast.Tree, rules ast.Rules, countAbove int) *compiler {
	code := &engine.Code{NumGroups: tree.NumGroups, CodeUnits: rules.CodeUnits, Canonicalize: rules.Canonicalize}
	code.EmptyAfterMatch = rules.EmptyAfterMatch
	code.VisitOnce = !rules.RejectEmptyIterations
	setPrefix(code, tree, &rules)
	setRequired(code, tree, &rules)
	code.Terminators = -1
	c := &compiler{code: code, rules: rules, risky: risky(tree.Root), countAbove: countAbove}
	if tree.Names != nil {
		names := tree.Names
		code.Names = &names
	}
	return c
}

// compile emits the program of a pattern of which size is the estimated number of instructions.
func (c *compiler) compile(tree *ast.Tree, size int) (*engine.Code, error) {
	code := c.code
	// Avoids growing the list again and again, and a large list that a pattern too large for it never fills.
	code.Insts = make([]engine.Inst, 0, min(size, preallocated)+frameInsts)
	root := tree.Root
	// Avoids pruning a tree that has no copies.
	if c.copied {
		if root = prune(tree.Root); root == nil {
			root = emptied(tree.Root)
		}
	}
	c.top = topAlternation(root)
	c.emit(engine.Inst{Op: engine.OpSave, Arg: 0})
	if err := c.node(root); err != nil {
		return nil, err
	}
	c.emit(engine.Inst{Op: engine.OpSave, Arg: 1})
	c.emit(engine.Inst{Op: engine.OpMatch})
	setFirst(code)
	setAnchored(code)
	code.MinLength = shortest(tree.Root)
	inners := setInner(code, tree, &c.rules)
	number(code, c.risky)
	code.Prepare()
	plan(code, tree, c.rules, inners)
	return code, nil
}

// topAlternation returns the alternation that n is, inside the groups around it, or nil.
func topAlternation(n *ast.Node) *ast.Node {
	for n.Kind == ast.KindGroup {
		n = n.Subs[0]
	}
	if n.Kind != ast.KindAlt {
		return nil
	}
	return n
}

// maxDFAInsts bounds the programs that are run as a DFA, as each state can hold each instruction.
const maxDFAInsts = 3000

func forDFA(code *engine.Code) bool {
	if len(code.Insts) > maxDFAInsts {
		return false
	}
	for i := range code.Insts {
		inst := &code.Insts[i]
		switch inst.Op { //nolint:exhaustive // only these keep a program from the DFA
		// An iteration that is to fail when it matches nothing depends on where it began, and a count on the
		// iterations before, which no state holds.
		case engine.OpLook, engine.OpLookEnd, engine.OpNot, engine.OpNotEnd, engine.OpBack, engine.OpBackref,
			engine.OpBackrefFold, engine.OpLoopMark, engine.OpLoopCheck, engine.OpCount, engine.OpLoop:
			return false
		case engine.OpAssert:
			if inst.Assert == ast.AssertFoldedWordBoundary || inst.Assert == ast.AssertNotFoldedWordBoundary {
				return false
			}
		}
	}
	return true
}

// reverse compiles the pattern read from right to left, for a DFA that finds where a match starts, or returns nil.
func reverse(tree *ast.Tree, rules ast.Rules) *engine.Code {
	code := &engine.Code{NumGroups: tree.NumGroups, CodeUnits: rules.CodeUnits, Canonicalize: rules.Canonicalize}
	code.Terminators = -1
	c := &compiler{code: code, rules: rules, backward: true, countAbove: unrolled}
	if err := c.node(tree.Root); err != nil {
		return nil
	}
	c.emit(engine.Inst{Op: engine.OpMatch})
	code.Prepare()
	return code
}

func setAnchored(code *engine.Code) {
	// The program starts by saving the start of the match.
	if len(code.Insts) > 1 {
		first := &code.Insts[1]
		code.Anchored = first.Op == engine.OpAssert && first.Assert == ast.AssertBeginText
	}
}

// number gives the branches their rows, and finds out whether backtracks are counted and failures can be remembered.
func number(code *engine.Code, risky bool) {
	code.Memoizable = true
	references := false
	// A program with a loop, or with a repetition that can go many ways, can take long to fail.
	code.Counted = risky
	for i := range code.Insts {
		switch inst := &code.Insts[i]; inst.Op { //nolint:exhaustive // only these matter here
		case engine.OpJmp:
			code.Counted = code.Counted || inst.Out <= i
		case engine.OpSplit:
			code.Counted = code.Counted || inst.Out <= i || inst.Alt <= i
			inst.Arg = int(code.Rows)
			code.Splits++
			// A row for the branch, and one for each iteration around it that can have begun at the position.
			code.Rows++
			for mark := inst.Arg2; mark > 0; mark = code.Insts[mark].Arg2 {
				code.Rows++
			}
		case engine.OpLoopNext:
			code.Counted = true
		case engine.OpBackref, engine.OpBackrefFold:
			references = true
		}
	}
	if references {
		code.Keyed = engine.Keyable(code)
		code.Memoizable = code.Keyed
	}
}

// Avoids a flag that the machine would read at each boundary.
func assertion(n *ast.Node, rules *ast.Rules) ast.Assertion {
	folded := n.Fold && rules.FoldedWordBoundary
	switch {
	case folded && n.Assert == ast.AssertWordBoundary:
		return ast.AssertFoldedWordBoundary
	case folded && n.Assert == ast.AssertNotWordBoundary:
		return ast.AssertNotFoldedWordBoundary
	}
	return n.Assert
}

func (c *compiler) lineTerminators() int {
	// Avoids allocating the set for a pattern without assertions.
	if c.code.Terminators < 0 {
		ranges := c.rules.LineTerminators
		if len(ranges) == 0 {
			ranges = []ast.Range{{Lo: '\n', Hi: '\n'}}
		}
		c.code.Sets = append(c.code.Sets, engine.Set{Ranges: ranges})
		c.code.Terminators = int32(len(c.code.Sets) - 1) //nolint:gosec // fewer sets than the limited instructions
	}
	return int(c.code.Terminators)
}

func (c *compiler) emit(in engine.Inst) int {
	c.code.Insts = append(c.code.Insts, in)
	return len(c.code.Insts) - 1
}

func (c *compiler) pc() int { return len(c.code.Insts) }

// size returns about how many instructions n compiles to, and no more than maxInsts.
// A rough count is enough, as a list of instructions that is too short only grows.
func (c *compiler) size(n *ast.Node) int {
	total := 0
	switch n.Kind {
	case ast.KindEmpty:
	case ast.KindRune, ast.KindAny, ast.KindClass, ast.KindAssert, ast.KindBackref:
		total = 1
	case ast.KindConcat, ast.KindAlt:
		for _, sub := range n.Subs {
			total = min(total+c.size(sub), maxInsts)
		}
		if n.Kind == ast.KindAlt {
			total += branchInsts * (len(n.Subs) - 1)
		}
	case ast.KindRepeat:
		total = c.repeatSize(n)
	case ast.KindGroup:
		total = slotsPerGroup + c.size(n.Subs[0])
	case ast.KindLook:
		total = lookInsts + c.size(n.Subs[0])
	}
	return min(total, maxInsts)
}

func (c *compiler) node(n *ast.Node) error {
	switch n.Kind {
	case ast.KindEmpty:
	case ast.KindRune:
		c.back()
		c.character(n)
	case ast.KindAny:
		c.back()
		c.emit(engine.Inst{Op: engine.OpAny})
	case ast.KindClass:
		c.back()
		c.class(n)
	case ast.KindAssert:
		c.emit(engine.Inst{Op: engine.OpAssert, Assert: assertion(n, &c.rules), Arg: c.lineTerminators()})
	case ast.KindConcat:
		return c.concat(n.Subs)
	case ast.KindAlt:
		return c.alt(n.Subs, n == c.top)
	case ast.KindRepeat:
		return c.repeat(n)
	case ast.KindGroup:
		if err := c.group(n); err != nil {
			return err
		}
	case ast.KindBackref:
		c.back()
		c.backref(n)
	case ast.KindLook:
		return c.look(n)
	}
	if c.pc() > maxInsts {
		return ErrTooLarge
	}
	return nil
}

func (c *compiler) concat(subs []*ast.Node) error {
	for i, sub := range subs {
		if c.backward {
			sub = subs[len(subs)-1-i]
		}
		if err := c.node(sub); err != nil {
			return err
		}
	}
	return nil
}

func (c *compiler) alt(subs []*ast.Node, top bool) error {
	if subs = factored(subs); len(subs) == 1 {
		return c.node(subs[0])
	}
	var jumps []int
	for i, sub := range subs {
		last := i == len(subs)-1
		split := -1
		if !last {
			split = c.split()
			c.code.Insts[split].Out = split + 1
		}
		// Avoids trying an alternative that can backtrack long where the text left is too short for it.
		if top && c.risky && risky(sub) {
			if fewest := shortest(sub); fewest > 1 {
				c.emit(engine.Inst{Op: engine.OpNeed, Arg: fewest})
			}
		}
		if err := c.node(sub); err != nil {
			return err
		}
		if last {
			break
		}
		jumps = append(jumps, c.emit(engine.Inst{Op: engine.OpJmp}))
		c.code.Insts[split].Alt = c.pc()
	}
	for _, j := range jumps {
		c.code.Insts[j].Out = c.pc()
	}
	return nil
}

func (c *compiler) group(n *ast.Node) error {
	first, second := slotsPerGroup*n.Index, slotsPerGroup*n.Index+1
	// A body read backward reaches the end of the group first.
	if c.backward {
		first, second = second, first
	}
	c.emit(engine.Inst{Op: engine.OpSave, Arg: first})
	if err := c.node(n.Subs[0]); err != nil {
		return err
	}
	c.emit(engine.Inst{Op: engine.OpSave, Arg: second})
	return nil
}

func (c *compiler) backref(n *ast.Node) {
	in := engine.Inst{Op: engine.OpBackref, Arg: n.Index}
	if n.Fold {
		in.Op = engine.OpBackrefFold
	}
	if n.Duplicated {
		in.Arg2 = 1
	}
	c.emit(in)
}

// look emits a body that consumes nothing.
func (c *compiler) look(n *ast.Node) error {
	open, end := engine.OpLook, engine.OpLookEnd
	if n.Negate {
		open, end = engine.OpNot, engine.OpNotEnd
	}
	// The end of the body learns from these how deep the stack was and where the body started.
	reg := c.register()
	c.register()
	outer := c.backward
	c.backward = n.Behind
	// Avoids a row for an iteration around the lookaround, which the body does not end.
	guard := c.guard
	c.guard = 0
	defer func() { c.backward, c.guard = outer, guard }()
	start := c.emit(engine.Inst{Op: open, Arg: reg})
	if err := c.node(n.Subs[0]); err != nil {
		return err
	}
	c.emit(engine.Inst{Op: end, Arg: reg})
	c.code.Insts[start].Out = c.pc()
	return nil
}

// back marks the next instruction to match what ends at the position, if the body is read backward.
func (c *compiler) back() {
	if c.backward {
		c.emit(engine.Inst{Op: engine.OpBack})
	}
}
