// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"errors"
	"slices"
	"unicode"

	"github.com/tom96da/re7/internal/ast"
)

// ErrTooLarge reports that a pattern compiles to more instructions than the engine accepts.
var ErrTooLarge = errors.New("engine: program too large")

const slotsPerGroup = 2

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

// maxInsts bounds the program size so that a counted repetition cannot exhaust memory.
const maxInsts = 1 << 16

type Op uint8

const (
	OpRune        Op = iota // Consume Rune.
	OpRuneFold              // Consume a code point that folds to Rune.
	OpAny                   // Consume any code point.
	OpClass                 // Consume a code point in Sets[Arg].
	OpSplit                 // Try Out first, then Alt.
	OpJmp                   // Continue at Out.
	OpSave                  // Store the position in capture slot Arg.
	OpAssert                // Check the assertion Assert, with the line terminators in Sets[Arg].
	OpResetCaps             // Clear capture slots Arg up to Arg2.
	OpLoopMark              // Store the position in register Arg.
	OpLoopCheck             // Fail when the position equals register Arg.
	OpMatch                 // Report a match.
	OpBackref               // Consume what group Arg holds, or one that shares its name if Arg2 is set.
	OpBackrefFold           // The same, ignoring case.
	OpLook                  // Start a body that must match, using registers Arg and Arg+1.
	OpLookEnd               // Go back to where the body of register Arg started.
	OpNot                   // Start a body that must not match, using register Arg, and continue at Out if it fails.
	OpNotEnd                // Fail, as the body of register Arg matched.
	OpBack                  // Match the next instruction against what ends at the position, and skip it.
)

// Inst is one instruction. Instructions that do not jump continue at the next one.
type Inst struct {
	Op        Op
	Assert    ast.Assertion
	Out, Alt  int
	Arg, Arg2 int
	Rune      rune
}

type Set struct {
	Ranges []ast.Range
	Negate bool
	Fold   bool // Also match a code point whose case variant is in Ranges.
}

// Prog holds a pointer to the names and a narrow count of registers to stay in its allocation size.
type Prog struct {
	Insts           []Inst
	Sets            []Set
	NumGroups       int
	names           *[]string // Nil if no group is named.
	canonicalize    func(rune) rune
	numRegs         int32
	codeUnits       bool
	emptyAfterMatch bool
}

func (s *Set) Contains(r rune) bool {
	in := s.has(r)
	if !in && s.Fold {
		for f := unicode.SimpleFold(r); f != r && !in; f = unicode.SimpleFold(f) {
			in = s.has(f)
		}
	}
	return in != s.Negate
}

func (s *Set) has(r rune) bool {
	for _, rg := range s.Ranges {
		if rg.Lo <= r && r <= rg.Hi {
			return true
		}
	}
	return false
}

func foldEqual(a, b rune) bool {
	if a == b {
		return true
	}
	for f := unicode.SimpleFold(a); f != a; f = unicode.SimpleFold(f) {
		if f == b {
			return true
		}
	}
	return false
}

type compiler struct {
	prog        *Prog
	rules       ast.Rules
	terminators int // Index in Sets of the line terminators, -1 until an assertion needs them.
	emptyLoops  int // Depth of loops with a nullable body.
	closures    map[*ast.Node][]ast.Range
	copied      bool // A repetition compiles its body more than once.
	backward    bool // What is being compiled is read from right to left.
}

func Compile(tree *ast.Tree, rules ast.Rules) (*Prog, error) {
	prog := &Prog{NumGroups: tree.NumGroups, codeUnits: rules.CodeUnits, canonicalize: rules.Canonicalize}
	prog.emptyAfterMatch = rules.EmptyAfterMatch
	c := &compiler{prog: prog, rules: rules, terminators: -1}
	if tree.Names != nil {
		names := tree.Names
		prog.names = &names
	}
	// Avoids growing the list again and again.
	prog.Insts = make([]Inst, 0, c.size(tree.Root)+frameInsts)
	root := tree.Root
	// Avoids pruning a tree that has no copies.
	if c.copied {
		if root = prune(tree.Root); root == nil {
			root = emptied(tree.Root)
		}
	}
	c.emit(Inst{Op: OpSave, Arg: 0})
	if err := c.node(root); err != nil {
		return nil, err
	}
	c.emit(Inst{Op: OpSave, Arg: 1})
	c.emit(Inst{Op: OpMatch})
	return c.prog, nil
}

// Avoids a flag that the machine would read at each boundary.
func (c *compiler) assertion(n *ast.Node) ast.Assertion {
	folded := n.Fold && c.rules.FoldedWordBoundary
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
	if c.terminators < 0 {
		ranges := c.rules.LineTerminators
		if len(ranges) == 0 {
			ranges = []ast.Range{{Lo: '\n', Hi: '\n'}}
		}
		c.prog.Sets = append(c.prog.Sets, Set{Ranges: ranges})
		c.terminators = len(c.prog.Sets) - 1
	}
	return c.terminators
}

func (c *compiler) emit(in Inst) int {
	c.prog.Insts = append(c.prog.Insts, in)
	return len(c.prog.Insts) - 1
}

func (c *compiler) pc() int { return len(c.prog.Insts) }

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
		c.emit(Inst{Op: OpAny})
	case ast.KindClass:
		c.back()
		c.class(n)
	case ast.KindAssert:
		c.emit(Inst{Op: OpAssert, Assert: c.assertion(n), Arg: c.lineTerminators()})
	case ast.KindConcat:
		return c.concat(n.Subs)
	case ast.KindAlt:
		return c.alt(n.Subs)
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

func (c *compiler) alt(subs []*ast.Node) error {
	if subs = factored(subs); len(subs) == 1 {
		return c.node(subs[0])
	}
	var jumps []int
	for i, sub := range subs {
		last := i == len(subs)-1
		split := -1
		if !last {
			split = c.split()
			c.prog.Insts[split].Out = split + 1
		}
		if err := c.node(sub); err != nil {
			return err
		}
		if last {
			break
		}
		jumps = append(jumps, c.emit(Inst{Op: OpJmp}))
		c.prog.Insts[split].Alt = c.pc()
	}
	for _, j := range jumps {
		c.prog.Insts[j].Out = c.pc()
	}
	return nil
}

func (c *compiler) repeat(n *ast.Node) error {
	sub := n.Subs[0]
	switch {
	case n.Hi >= 0:
		return c.bounded(sub, n.Lo, n.Hi, n.Lazy)
	case c.rules.RejectEmptyIterations:
		if err := c.copies(sub, n.Lo); err != nil {
			return err
		}
		return c.star(sub, n.Lazy)
	case n.Lo == 0 && !nullable(sub):
		return c.star(sub, n.Lazy)
	case n.Lo == 0:
		// A star would lose the one empty pass.
		c.emptyLoops++
		defer func() { c.emptyLoops-- }()
		skip := c.split()
		if err := c.plus(sub, n.Lazy); err != nil {
			return err
		}
		c.branch(skip, c.pc(), n.Lazy)
		return nil
	default:
		if err := c.copies(sub, n.Lo-1); err != nil {
			return err
		}
		return c.plus(sub, n.Lazy)
	}
}

func (c *compiler) repeatSize(n *ast.Node) int {
	c.copied = c.copied || n.Lo > 1 || n.Hi > 1
	body := c.size(n.Subs[0])
	if first, end := groupSlots(n.Subs[0]); c.rules.ResetCaptures && first < end {
		body++
	}
	guard := 0
	if c.rules.RejectEmptyIterations {
		guard = guardInsts
	}
	required := times(n.Lo, body)
	switch {
	case n.Hi >= 0:
		return required + times(n.Hi-n.Lo, body+guard+1)
	case !c.rules.RejectEmptyIterations && n.Lo > 0:
		return required + 1
	default:
		return required + body + guard + branchInsts
	}
}

func (c *compiler) copies(sub *ast.Node, count int) error {
	for range count {
		start := c.pc()
		if err := c.iteration(sub); err != nil {
			return err
		}
		if c.pc() == start {
			// Copies of nothing never reach the limit on instructions.
			break
		}
	}
	return nil
}

func (c *compiler) bounded(sub *ast.Node, low, high int, lazy bool) error {
	if err := c.copies(sub, low); err != nil {
		return err
	}
	var splits []int
	for range high - low {
		splits = append(splits, c.split())
		var err error
		if c.rules.RejectEmptyIterations {
			err = c.checked(sub)
		} else {
			err = c.iteration(sub)
		}
		if err != nil {
			return err
		}
	}
	for _, split := range splits {
		c.branch(split, c.pc(), lazy)
	}
	return nil
}

func (c *compiler) star(sub *ast.Node, lazy bool) error {
	loop := c.pc()
	split := c.split()
	var err error
	if c.rules.RejectEmptyIterations {
		err = c.checked(sub)
	} else {
		err = c.iteration(sub)
	}
	if err != nil {
		return err
	}
	c.emit(Inst{Op: OpJmp, Out: loop})
	c.branch(split, c.pc(), lazy)
	return nil
}

func (c *compiler) plus(sub *ast.Node, lazy bool) error {
	if nullable(sub) {
		c.emptyLoops++
		defer func() { c.emptyLoops-- }()
	}
	body := c.pc()
	if err := c.iteration(sub); err != nil {
		return err
	}
	split := c.split()
	again, exit := body, c.pc()
	if lazy {
		again, exit = exit, again
	}
	c.prog.Insts[split].Out, c.prog.Insts[split].Alt = again, exit
	return nil
}

func (c *compiler) split() int {
	// Guarding only the loop head gives other captures than Go's regexp.
	if !c.rules.RejectEmptyIterations && c.emptyLoops > 0 {
		reg := c.register()
		c.emit(Inst{Op: OpLoopCheck, Arg: reg})
		c.emit(Inst{Op: OpLoopMark, Arg: reg})
	}
	return c.emit(Inst{Op: OpSplit})
}

// branch makes the split choose between the code that follows it and exit.
func (c *compiler) branch(split, exit int, lazy bool) {
	body := split + 1
	if lazy {
		body, exit = exit, body
	}
	c.prog.Insts[split].Out, c.prog.Insts[split].Alt = body, exit
}

func (c *compiler) register() int {
	c.prog.numRegs++
	return int(c.prog.numRegs) - 1
}

func (c *compiler) iteration(sub *ast.Node) error {
	if first, end := groupSlots(sub); c.rules.ResetCaptures && first < end {
		c.emit(Inst{Op: OpResetCaps, Arg: first, Arg2: end})
	}
	return c.node(sub)
}

// checked emits an iteration that fails when it matches the empty string.
func (c *compiler) checked(sub *ast.Node) error {
	reg := c.register()
	c.emit(Inst{Op: OpLoopMark, Arg: reg})
	if err := c.iteration(sub); err != nil {
		return err
	}
	c.emit(Inst{Op: OpLoopCheck, Arg: reg})
	return nil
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
