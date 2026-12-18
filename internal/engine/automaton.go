// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"slices"
	"unicode/utf16"
	"unicode/utf8"
)

// automaton finds the needles of a pattern in one pass over a text of one encoding. It is an Aho-Corasick automaton
// over classes of code units, with a row of next states for each state.
type automaton struct {
	low [lowLimit]uint16 // The class of each unit below lowLimit.
	// The classes of the units of UTF-16 from lowLimit up, by the high byte, or nil where no needle has such a unit.
	pages [lowLimit]*[lowLimit]uint16
	// The state that follows each state and class. A state is where its row starts, and the states where a needle ends
	// come before ending.
	next         []uint32
	stride       int // The classes, which are the length of a row.
	root, ending uint32
	// By row.
	depth       []int32      // How many units the state has read since a needle could start.
	longest     []int32      // The units of the longest needle that ends at the state, or 0.
	first       []int32      // The needle that the state is all of that the pattern tries first, or -1.
	fingerprint *fingerprint // Nil where the places that a needle can start at are not looked for with vectors.
	none        bool         // No needle can be in a text of the encoding.
	reach       int          // The units of the longest needle.
	gaveUp      bool         // The needles do not fit into an automaton.
}

// maxCells bounds the next states of an automaton, which take four bytes each.
const maxCells = 1 << 22

// A build is tried only if the states of the needles, without counting those that they share, are at most boundShare
// times as many as fit.
const boundShare = 4

const unitValues = 1 << 16

// Class 0 of a builder is that of the units that no needle has, and state 0 is the root.
type builder struct {
	form    int
	classes []uint16 // The class of each unit, or 0.
	sizes   []int    // The units in each class.
	next    []uint32
	depth   []int32
	first   []int32
	units   []uint16 // The units of the last character encoded.
	bound   int      // How many states the needles take at most.
	gaveUp  bool
}

func build(needles []Needle, form int) *automaton {
	b := &builder{form: form, classes: make([]uint16, lowLimit), sizes: []int{0}}
	if form == formUTF16 {
		b.classes = make([]uint16, unitValues)
	}
	kept := 0
	for i := range needles {
		if b.classify(&needles[i]) {
			kept++
		}
		// Avoids making states for needles that cannot fit, as for the case variants of many characters.
		if b.gaveUp || b.bound > maxCells/len(b.sizes)*boundShare {
			return &automaton{gaveUp: true}
		}
	}
	if kept == 0 {
		return &automaton{none: true}
	}
	b.newState(0)
	for i := range needles {
		b.insert(&needles[i], int32(i))
		if b.gaveUp {
			return &automaton{gaveUp: true}
		}
	}
	fp := fingerprintIfUsed(b)
	auto := b.finish()
	auto.fingerprint = fp
	return auto
}

// encode returns the units of r, or none if no text of the encoding has it.
func (b *builder) encode(r rune) []uint16 {
	b.units = b.units[:0]
	switch b.form {
	case formUTF8:
		var bytes [utf8.UTFMax]byte
		for _, unit := range bytes[:utf8.EncodeRune(bytes[:], r)] {
			b.units = append(b.units, uint16(unit))
		}
	case formLatin1:
		if r <= 0xff { //nolint:mnd // what a byte holds
			b.units = append(b.units, uint16(r)) //nolint:gosec // r is at most 0xff
		}
	default:
		b.units = utf16.AppendRune(b.units, r)
	}
	return b.units
}

// members returns the characters that match at the character r of the needle, which is the i-th.
func members(needle *Needle, i int, r rune) []rune {
	if len(needle.Sets) == 0 || needle.Sets[i] == nil {
		return []rune{r}
	}
	return needle.Sets[i]
}

// classify reports whether a text of the encoding can have the needle. The units of the characters that match at one
// place of it, where each is one unit, make one class, and any other unit is a class of its own.
func (b *builder) classify(needle *Needle) bool {
	i, paths, length := 0, 1, 0
	for _, r := range needle.Text {
		ways, widest := b.classifyAt(members(needle, i, r))
		if ways == 0 {
			return false
		}
		i++
		paths, length = min(paths*ways, maxCells), length+widest
	}
	b.bound = min(b.bound+paths*length, maxCells*maxCells)
	return true
}

// classifyAt gives classes to the units of the characters that match at one place of a needle, and returns in how many
// ways the place can be written and the units of the longest.
func (b *builder) classifyAt(matching []rune) (int, int) {
	var alone []uint16
	ways, widest := 0, 0
	for _, r := range matching {
		units := b.encode(r)
		widest = max(widest, len(units))
		switch {
		case len(units) == 1:
			alone = append(alone, units[0])
		case len(units) > 1:
			ways++
			for i := range units {
				b.join(units[i : i+1])
			}
		}
	}
	if len(alone) > 0 {
		ways++
		b.join(alone)
	}
	return ways, widest
}

func (b *builder) join(units []uint16) {
	if class := b.classes[units[0]]; class != 0 {
		if b.sizes[class] != len(units) || slices.ContainsFunc(units, func(u uint16) bool { return b.classes[u] != class }) {
			b.gaveUp = true
		}
		return
	}
	class := uint16(len(b.sizes)) //nolint:gosec // at most one class for each of unitValues
	b.sizes = append(b.sizes, len(units))
	for _, unit := range units {
		if b.classes[unit] != 0 {
			b.gaveUp = true
		}
		b.classes[unit] = class
	}
}

func (b *builder) newState(depth int32) uint32 {
	if (len(b.depth)+1)*len(b.sizes) > maxCells {
		b.gaveUp = true
		return 0
	}
	b.next = append(b.next, make([]uint32, len(b.sizes))...)
	b.depth = append(b.depth, depth)
	b.first = append(b.first, -1)
	return uint32(len(b.depth) - 1) //nolint:gosec // bounded by maxCells
}

func (b *builder) child(state uint32, class uint16) uint32 {
	cell := int(state)*len(b.sizes) + int(class)
	if b.next[cell] == 0 {
		made := b.newState(b.depth[state] + 1)
		if b.gaveUp {
			return 0
		}
		b.next[cell] = made
	}
	return b.next[cell]
}

// insert adds the paths of the needle, one for each way its characters can be written in the encoding.
func (b *builder) insert(needle *Needle, index int32) {
	if needle.Sets != nil {
		b.insertWays(needle, index)
		return
	}
	state := uint32(0)
	for _, r := range needle.Text {
		units := b.encode(r)
		if len(units) == 0 {
			return
		}
		for _, unit := range units {
			if state = b.child(state, b.classes[unit]); b.gaveUp {
				return
			}
		}
	}
	b.end(state, index)
}

func (b *builder) insertWays(needle *Needle, index int32) {
	steps := make([][][]uint16, 0, len(needle.Sets))
	i := 0
	for _, r := range needle.Text {
		ways := b.waysAt(members(needle, i, r))
		if len(ways) == 0 {
			return
		}
		i++
		steps = append(steps, ways)
	}
	b.follow(0, steps, index)
}

// waysAt returns the classes of each way that the characters matching at one place of a needle are written.
func (b *builder) waysAt(matching []rune) [][]uint16 {
	var ways [][]uint16
	alone := false
	for _, r := range matching {
		units := b.encode(r)
		// The characters of one unit share a class, and so a way.
		if len(units) == 0 || len(units) == 1 && alone {
			continue
		}
		alone = alone || len(units) == 1
		way := make([]uint16, len(units))
		for j, unit := range units {
			way[j] = b.classes[unit]
		}
		ways = append(ways, way)
	}
	return ways
}

func (b *builder) end(state uint32, index int32) {
	if b.first[state] < 0 {
		b.first[state] = index
	}
}

func (b *builder) follow(state uint32, steps [][][]uint16, index int32) {
	for i, ways := range steps {
		for _, way := range ways[1:] {
			b.follow(b.walk(state, way), steps[i+1:], index)
		}
		if state = b.walk(state, ways[0]); b.gaveUp {
			return
		}
	}
	b.end(state, index)
}

func (b *builder) walk(state uint32, way []uint16) uint32 {
	for _, class := range way {
		if state = b.child(state, class); b.gaveUp {
			return 0
		}
	}
	return state
}

// finish fills in the next states that the needles leave out, from the states nearer the root first.
func (b *builder) finish() *automaton {
	stride, states := len(b.sizes), len(b.depth)
	// The state of the longest end of what a state has read that a needle starts with.
	fail := make([]uint32, states)
	longest := make([]int32, states)
	order := make([]uint32, 1, states)
	for i := 0; i < len(order); i++ {
		state := order[i]
		row := b.next[int(state)*stride : (int(state)+1)*stride]
		back := b.next[int(fail[state])*stride:]
		for class, child := range row {
			switch {
			case child != 0:
				if state != 0 {
					fail[child] = back[class]
				}
				order = append(order, child)
			case state != 0:
				row[class] = back[class]
			}
		}
		longest[state] = longest[fail[state]]
		if b.first[state] >= 0 {
			longest[state] = b.depth[state]
		}
	}
	return b.renumber(longest)
}

// renumber makes the automaton, with the states where a needle ends before the others.
func (b *builder) renumber(longest []int32) *automaton {
	stride, states := len(b.sizes), len(b.depth)
	number := make([]uint32, states)
	auto := &automaton{stride: stride, next: make([]uint32, states*stride)}
	auto.depth, auto.longest, auto.first = make([]int32, states), make([]int32, states), make([]int32, states)
	count := uint32(0)
	// Avoids reading more than the next state for each unit, as one comparison tells whether a needle ends there.
	for _, ends := range [...]bool{true, false} {
		for state := range states {
			if longest[state] > 0 == ends {
				number[state] = count
				count++
			}
		}
		if ends {
			auto.ending = count * uint32(stride) //nolint:gosec // bounded by maxCells
		}
	}
	for state := range states {
		row := int(number[state])
		// Avoids a multiplication for each unit, as a state is where its row starts.
		for class := range stride {
			auto.next[row*stride+class] = number[b.next[state*stride+class]] * uint32(stride) //nolint:gosec // bounded
		}
		auto.depth[row], auto.longest[row], auto.first[row] = b.depth[state], longest[state], b.first[state]
		auto.reach = max(auto.reach, int(longest[state]))
	}
	auto.root = number[0] * uint32(stride) //nolint:gosec // bounded by maxCells
	auto.classify(b.classes)
	return auto
}

func (a *automaton) classify(classes []uint16) {
	for unit, class := range classes {
		switch {
		case unit < lowLimit:
			a.low[unit] = class
		case class != 0:
			page := &a.pages[unit/lowLimit]
			if *page == nil {
				*page = new([lowLimit]uint16)
			}
			(*page)[unit%lowLimit] = class
		}
	}
}
