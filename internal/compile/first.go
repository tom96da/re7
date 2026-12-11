// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package compile

import (
	"math/bits"
	"unicode"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/engine"
)

// maxFirst is how many units a match may start with for a search to jump over the others.
const maxFirst = 128

const units = 256

// setFirst finds the units that a match can start with, so that a search can jump over the others.
func setFirst(code *engine.Code) {
	if code.Prefix != "" {
		return
	}
	var from reach
	if !from.walk(code) {
		return
	}
	code.First, code.Jumps = from.first, true
}

const wordBits = 64

type bitset [units / wordBits]uint64

func (b *bitset) add(unit rune) { b[unit/wordBits] |= 1 << (unit % wordBits) }

// addRange expects low and high to be units.
func (b *bitset) addRange(low, high rune) {
	for word := low / wordBits; word <= high/wordBits; word++ {
		from, to := max(low, word*wordBits), min(high, word*wordBits+wordBits-1)
		b[word] |= (^uint64(0) << (from % wordBits)) & (^uint64(0) >> (wordBits - 1 - to%wordBits))
	}
}

func (b *bitset) count() int {
	total := 0
	for _, word := range b {
		total += bits.OnesCount64(word)
	}
	return total
}

// reach is the walk over the instructions from the start, to the ones that read a character.
type reach struct {
	first bitset
	// Where the walk goes next. A pattern that needs more room than this gives up the walk.
	pending [maxPending]int
	waiting int
	seen    []uint64
}

const maxPending = 32

// walk reports false if a match can start with anything.
func (r *reach) walk(code *engine.Code) bool {
	for pc := 0; ; {
		// Avoids walking on once there are too many to jump over the rest.
		if !r.follow(code, pc) || r.first.count() > maxFirst {
			return false
		}
		if r.waiting == 0 {
			return true
		}
		r.waiting--
		pc = r.pending[r.waiting]
	}
}

func (r *reach) follow(code *engine.Code, pc int) bool {
	for !r.visited(pc) {
		inst := &code.Insts[pc]
		switch inst.Op { //nolint:exhaustive // anything else gives up
		case engine.OpSave, engine.OpResetCaps, engine.OpLoopMark, engine.OpLoopCheck, engine.OpAssert, engine.OpNeed,
			engine.OpLoop:
			pc++
		case engine.OpCount:
			// A count that can be of nothing goes on after the character too.
			if inst.Arg == 0 && !r.put(pc+engine.CountInsts) {
				return false
			}
			pc++
		case engine.OpJmp, engine.OpSplit, engine.OpLoopHead, engine.OpLoopNext:
			var ok bool
			if pc, ok = r.branch(code, pc); !ok {
				return false
			}
		case engine.OpRune:
			if inst.Rune < units {
				r.first.add(inst.Rune)
			}
			return true
		case engine.OpRuneFold:
			r.first.orbit(inst.Rune)
			return true
		case engine.OpClass:
			return r.members(&code.Sets[inst.Arg])
		default:
			return false
		}
	}
	return true
}

// branch returns where the walk goes on after a jump or a split, and puts the other way aside.
func (r *reach) branch(code *engine.Code, pc int) (int, bool) {
	inst := &code.Insts[pc]
	if r.seen == nil {
		// Avoids the list while no loop is possible.
		r.seen = make([]uint64, len(code.Insts)/bits.UintSize+1)
		r.visited(pc)
	}
	// A loop head is taken as a branch both ways, which is all that its count can choose from.
	if (inst.Op == engine.OpSplit || inst.Op == engine.OpLoopHead) && !r.put(inst.Alt) {
		return 0, false
	}
	return inst.Out, true
}

// put sets pc aside for the walk to go on from later, and reports false if there is no room.
func (r *reach) put(pc int) bool {
	if r.waiting == maxPending {
		return false
	}
	r.pending[r.waiting] = pc
	r.waiting++
	return true
}

// visited reports whether the walk has been at pc, and marks that it is there now.
func (r *reach) visited(pc int) bool {
	if r.seen == nil {
		return false
	}
	word, bit := pc/bits.UintSize, uint(pc%bits.UintSize)
	was := r.seen[word]&(1<<bit) != 0
	r.seen[word] |= 1 << bit
	return was
}

// orbit adds c and the characters that fold to it, as far as a byte holds them.
func (b *bitset) orbit(c rune) {
	for f := c; ; {
		if f < units {
			b.add(f)
		}
		if f = unicode.SimpleFold(f); f == c {
			return
		}
	}
}

// members adds the bytes that a set holds, and reports false if it can hold more than that by case.
func (r *reach) members(set *engine.Set) bool {
	var held bitset
	for _, span := range set.Ranges {
		// Avoids a call for a range of characters that no byte holds.
		if span.Lo >= units && !set.Fold {
			continue
		}
		if !held.span(span, set.Fold) {
			return false
		}
		// Avoids going through the ranges of a set that has too many already, as a letter has hundreds.
		if !set.Negate && held.count() > maxFirst {
			return false
		}
	}
	for i := range held {
		if set.Negate {
			held[i] = ^held[i]
		}
		r.first[i] |= held[i]
	}
	return true
}

// span adds the units of a range, or returns false if a character beyond a byte can be a case variant of one in it.
func (b *bitset) span(span ast.Range, fold bool) bool {
	if fold && span.Hi >= units {
		return false
	}
	low, high := max(span.Lo, 0), min(span.Hi, units-1)
	switch {
	case low > high:
	case fold:
		for c := low; c <= high; c++ {
			b.orbit(c)
		}
	default:
		b.addRange(low, high)
	}
	return true
}
