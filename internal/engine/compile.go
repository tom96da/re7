// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"errors"
	"unicode"
	"unicode/utf8"

	"github.com/tom96da/re7/internal/ast"
)

// ErrTooLarge reports that a pattern compiles to more instructions than the engine accepts.
var ErrTooLarge = errors.New("engine: program too large")

const slotsPerGroup = 2

// maxInsts bounds the program size so that a counted repetition cannot exhaust memory.
const maxInsts = 1 << 16

type Op uint8

const (
	OpRune      Op = iota // Consume Rune.
	OpRuneFold            // Consume a code point that folds to Rune.
	OpAny                 // Consume any code point.
	OpClass               // Consume a code point in Sets[Arg].
	OpSplit               // Try Out first, then Alt.
	OpJmp                 // Continue at Out.
	OpSave                // Store the position in capture slot Arg.
	OpAssert              // Check the assertion Assert, with the line terminators in Sets[Arg].
	OpResetCaps           // Clear capture slots Arg up to Arg2.
	OpLoopMark            // Store the position in register Arg.
	OpLoopCheck           // Fail when the position equals register Arg.
	OpMatch               // Report a match.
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

type Prog struct {
	Insts     []Inst
	Sets      []Set
	NumGroups int
	numRegs   int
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

// next decodes the code point at pos. The width is 0 at the end of s.
func next(s string, pos int) (rune, int) {
	if pos >= len(s) {
		return 0, 0
	}
	if c := s[pos]; c < utf8.RuneSelf {
		return rune(c), 1
	}
	return utf8.DecodeRuneInString(s[pos:])
}

type compiler struct {
	prog          *Prog
	resetCaptures bool
}

func Compile(tree *ast.Tree) (*Prog, error) {
	c := &compiler{prog: &Prog{NumGroups: tree.NumGroups}, resetCaptures: tree.ResetCaptures}
	c.emit(Inst{Op: OpSave, Arg: 0})
	if err := c.node(tree.Root); err != nil {
		return nil, err
	}
	c.emit(Inst{Op: OpSave, Arg: 1})
	c.emit(Inst{Op: OpMatch})
	return c.prog, nil
}

func (c *compiler) emit(in Inst) int {
	c.prog.Insts = append(c.prog.Insts, in)
	return len(c.prog.Insts) - 1
}

func (c *compiler) pc() int { return len(c.prog.Insts) }

func (c *compiler) node(n *ast.Node) error {
	switch n.Kind {
	case ast.KindEmpty:
	case ast.KindRune:
		op := OpRune
		if n.Fold {
			op = OpRuneFold
		}
		c.emit(Inst{Op: op, Rune: n.Rune})
	case ast.KindAny:
		c.emit(Inst{Op: OpAny})
	case ast.KindClass:
		c.prog.Sets = append(c.prog.Sets, Set{Ranges: n.Ranges, Negate: n.Negate, Fold: n.Fold})
		c.emit(Inst{Op: OpClass, Arg: len(c.prog.Sets) - 1})
	case ast.KindAssert:
		c.prog.Sets = append(c.prog.Sets, Set{Ranges: n.Ranges})
		c.emit(Inst{Op: OpAssert, Assert: n.Assert, Arg: len(c.prog.Sets) - 1})
	case ast.KindConcat:
		return c.concat(n.Subs)
	case ast.KindAlt:
		return c.alt(n.Subs)
	case ast.KindRepeat:
		return c.repeat(n)
	case ast.KindGroup:
		c.emit(Inst{Op: OpSave, Arg: slotsPerGroup * n.Index})
		if err := c.node(n.Subs[0]); err != nil {
			return err
		}
		c.emit(Inst{Op: OpSave, Arg: slotsPerGroup*n.Index + 1})
	}
	if c.pc() > maxInsts {
		return ErrTooLarge
	}
	return nil
}

func (c *compiler) concat(subs []*ast.Node) error {
	for _, sub := range subs {
		if err := c.node(sub); err != nil {
			return err
		}
	}
	return nil
}

func (c *compiler) alt(subs []*ast.Node) error {
	var jumps []int
	for i, sub := range subs {
		last := i == len(subs)-1
		split := -1
		if !last {
			split = c.emit(Inst{Op: OpSplit, Out: c.pc() + 1})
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
	first, end := groupSlots(sub)
	for range n.Lo {
		if err := c.iteration(sub, first, end, false); err != nil {
			return err
		}
	}
	var splits []int
	if n.Hi < 0 {
		loop := c.pc()
		splits = append(splits, c.emit(Inst{Op: OpSplit}))
		if err := c.iteration(sub, first, end, true); err != nil {
			return err
		}
		c.emit(Inst{Op: OpJmp, Out: loop})
	} else {
		for range n.Hi - n.Lo {
			splits = append(splits, c.emit(Inst{Op: OpSplit}))
			if err := c.iteration(sub, first, end, true); err != nil {
				return err
			}
		}
	}
	for _, s := range splits {
		body, exit := s+1, c.pc()
		if n.Lazy {
			body, exit = exit, body
		}
		c.prog.Insts[s].Out, c.prog.Insts[s].Alt = body, exit
	}
	return nil
}

// iteration emits one pass over sub. A pass that follows the minimum count fails when it matches
// the empty string, which is how the loop is kept from running forever.
func (c *compiler) iteration(sub *ast.Node, first, end int, checked bool) error {
	if c.resetCaptures && first < end {
		c.emit(Inst{Op: OpResetCaps, Arg: first, Arg2: end})
	}
	reg := c.prog.numRegs
	if checked {
		c.prog.numRegs++
		c.emit(Inst{Op: OpLoopMark, Arg: reg})
	}
	if err := c.node(sub); err != nil {
		return err
	}
	if checked {
		c.emit(Inst{Op: OpLoopCheck, Arg: reg})
	}
	return nil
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
