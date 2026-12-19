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

// maxUnrolled is in instructions. A longer repetition is counted, as the program would be too long to run as a DFA,
// which is what copies are faster for.
const maxUnrolled = maxDFAInsts

// unrolled is the value of countAbove for a compiler that counts no repetition.
const unrolled = -1

type compiler struct {
	code        *engine.Code
	rules       ast.Rules
	emptyLoops  int // Depth of loops with a nullable body.
	counting    int // Depth of counted loops.
	repeats     int // Depth of repetitions.
	looks       int // Depth of lookarounds.
	countAbove  int // A repetition that would be written out to more instructions than this is counted.
	closures    map[*ast.Node][]ast.Range
	classes     map[*ast.Node]int // The set of each class compiled so far.
	copied      bool              // A repetition compiles its body more than once.
	someCounted bool              // A repetition is counted, which the sizing of the pattern finds out.
	backward    bool              // What is being compiled is read from right to left.
	risky       bool              // A repetition in the pattern can match one text in many ways.
	references  bool              // The pattern has a back reference, which the sizing of the pattern finds out.
	again       int               // Depth of copies of a body that was emitted before.
	// Where the innermost iteration around what is being compiled begins, an OpLoopMark or an OpLoopHead, or 0.
	within int32
	// How a branch here remembers its failures, which is 0 outside every counted loop.
	memory int
	// The alternation that the whole pattern is, whose alternatives each check that the text left is long enough.
	top  *ast.Node
	root *ast.Node // The whole pattern, as it was parsed.
	// Whether the whole pattern takes a text in one way only, once judged is set.
	oneWay, judged bool
}

func Compile(tree *ast.Tree, rules ast.Rules) (*engine.Code, error) {
	c := newCompiler(tree, rules, maxUnrolled)
	size := c.size(tree.Root)
	// With a back reference, a failure is kept with the groups that can still be read. Each copy has its own, and the
	// iterations of a count would share those of them all, which fills the table.
	if c.references && c.someCounted {
		c.countAbove, c.someCounted = unrolled, false
		size = c.size(tree.Root)
	}
	// Avoids writing out a pattern that cannot fit, which would take long and much memory before it fails.
	if size+frameInsts <= maxInsts || c.least(tree.Root)+frameInsts <= maxInsts {
		code, err := c.compile(tree, size)
		if !errors.Is(err, ErrTooLarge) {
			return code, err
		}
	}
	// A pattern that does not fit with its short repetitions written out counts them all.
	c = newCompiler(tree, rules, 0)
	return c.compile(tree, c.size(tree.Root))
}

func newCompiler(tree *ast.Tree, rules ast.Rules, countAbove int) *compiler {
	code := &engine.Code{NumGroups: tree.NumGroups, CodeUnits: rules.CodeUnits, Canonicalize: rules.Canonicalize}
	code.EmptyAfterMatch = rules.EmptyAfterMatch
	code.VisitOnce = !rules.RejectEmptyIterations
	setPrefix(code, tree, &rules)
	setRequired(code, tree, &rules)
	code.Terminators = -1
	c := &compiler{code: code, rules: rules, countAbove: countAbove, root: tree.Root}
	c.risky = risky(tree.Root)
	if tree.Names != nil {
		code.Names = engine.NewGroupNames(tree.Names)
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
	code.EndAnchored = endAnchored(tree.Root)
	code.Folded = code.Prefix == "" && !code.Anchored && startsFolded(tree.Root)
	code.MinLength = shortest(tree.Root)
	inners := setInner(code, tree, &c.rules)
	if !number(code, c.risky) {
		return nil, ErrTooLarge
	}
	// Avoids going through the program for a pattern that counts no repetition, as most do not.
	if c.someCounted {
		setUnitsAfter(code)
	}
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

// endAnchored reports whether a match of n can end only at the end of the text, which is so when n ends with the
// assertion for it, or every alternative of n does.
func endAnchored(n *ast.Node) bool {
	switch n.Kind { //nolint:exhaustive // what is not read here does not end a match at the end of the text
	case ast.KindAssert:
		return n.Assert == ast.AssertEndText
	case ast.KindConcat:
		return len(n.Subs) > 0 && endAnchored(n.Subs[len(n.Subs)-1])
	case ast.KindGroup:
		return endAnchored(n.Subs[0])
	case ast.KindAlt:
		for _, sub := range n.Subs {
			if !endAnchored(sub) {
				return false
			}
		}
		return len(n.Subs) > 0
	}
	return false
}

// number gives the branches their rows, and finds out whether backtracks are counted and failures can be remembered.
// It reports false if a branch in counted loops needs more rows than can be numbered.
func number(code *engine.Code, risky bool) bool {
	code.Memoizable = true
	references, inLoops := false, false
	rows := 0
	// A program with a loop, or with a repetition that can go many ways, can take long to fail.
	code.Counted = risky
	for i := range code.Insts {
		switch inst := &code.Insts[i]; inst.Op { //nolint:exhaustive // only these matter here
		case engine.OpJmp:
			code.Counted = code.Counted || inst.Out <= i
		case engine.OpSplit:
			code.Counted = code.Counted || inst.Out <= i || inst.Alt <= i
			code.Splits++
			inLoops = inLoops || inst.Arg2 > 0
			// The rows of the branches outside every counted loop come first, so that a table can hold them alone.
			if inst.Arg2 == 0 {
				own, _ := code.RowsOf(inst)
				inst.Arg, rows = rows, rows+own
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
	if rows > engine.MaxRows {
		code.Memoizable = false
		return true
	}
	code.PlainRows, code.Rows = int32(rows), int32(rows)
	// Avoids going through the program again for a pattern without a counted loop, as most are.
	return !inLoops || giveLoopRows(code)
}

// giveLoopRows gives each remembered branch in a counted loop its first row, among the rows of bits after those of
// the branches outside counted loops or among the rows of least counts. It reports false if they are too many.
func giveLoopRows(code *engine.Code) bool {
	rows, least := int(code.Rows), 0
	for i := range code.Insts {
		inst := &code.Insts[i]
		if inst.Op != engine.OpSplit || inst.Arg2 <= 0 {
			continue
		}
		// A table keyed by what groups hold has no rows of least counts.
		if code.Keyed {
			inst.Arg2 = engine.PerCount
		}
		own, ok := code.RowsOf(inst)
		if inst.Arg2 == engine.Monotone {
			inst.Arg, least = least, least+own
		} else {
			inst.Arg, rows = rows, rows+own
		}
		if !ok || rows > engine.MaxRows || least > engine.MaxRows {
			return false
		}
	}
	code.Rows, code.Least = int32(rows), int32(least) //nolint:gosec // no more than engine.MaxRows
	return true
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
	case ast.KindRune, ast.KindAny, ast.KindClass, ast.KindAssert:
		total = 1
	case ast.KindBackref:
		// Avoids going through the pattern once more to find out whether it has a back reference.
		c.references = true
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
	c.looks++
	defer func() { c.looks-- }()
	outer := c.backward
	c.backward = n.Behind
	// Avoids rows for the iterations and counts around the lookaround, whose ends the body does not reach.
	within, memory := c.within, c.memory
	c.within, c.memory = 0, 0
	defer func() { c.backward, c.within, c.memory = outer, within, memory }()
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
