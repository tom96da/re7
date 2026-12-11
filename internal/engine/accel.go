// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"slices"
	"unicode"
	"unicode/utf8"
)

// A state that leads back to itself on all but a few characters is accelerated. A search in it looks for the first
// units of those characters, the needles, instead of taking a transition for each character. A needle is never a
// unit inside a character, such as a continuation byte of UTF-8, so the search stops where a character starts.

// maxNeedles is how many units a search looks for at most.
const maxNeedles = 3

// The encodings and modes that a text is read in, each of which has needles of its own.
const (
	readUTF8 = iota
	readUTF8Units
	readLatin1
	readUTF16
	readUTF16Units
	readings
)

// Avoids telling the classes of all characters apart, and going through them for a state, when there are too many.
const (
	maxCuts         = 512
	maxAccelClasses = 64
	maxFoldRunes    = 128
)

const (
	surrogateMin = 0xd800
	lowMin       = 0xdc00
	surrogateMax = 0xdfff
	bmpMax       = 0xffff
	supplemental = 0x10000
	surrogateBit = 10
)

// The UTF-8 lead bytes, and the shifts that give them from a character.
const (
	twoByteMax = 0x7ff
	twoLead    = 0xc0
	threeLead  = 0xe0
	fourLead   = 0xf0
	twoShift   = 6
	threeShift = 12
	fourShift  = 18
)

type accel struct {
	needles [readings]needles
}

type needles struct {
	n     int8 // How many units there are, or -1 if the state is not accelerated in the reading.
	units [maxNeedles]uint16
}

// span is the characters from lo to the lo of the next span, which all have one class.
type span struct {
	lo    rune
	class int
}

func readingOf[M mode, T Unit]() int {
	switch {
	case isLatin1[T]():
		return readLatin1
	case isUTF8[T]() && inUnits[M]():
		return readUTF8Units
	case isUTF8[T]():
		return readUTF8
	case inUnits[M]():
		return readUTF16Units
	}
	return readUTF16
}

// needlesIn returns the needles of the state in a reading, or nil if it is not accelerated.
func (st *dstate) needlesIn(reading int) *needles {
	if st.accel == nil || st.accel.needles[reading].n < 0 {
		return nil
	}
	return &st.accel.needles[reading]
}

// accelerate finds the needles of a state that leads back to itself.
func (d *dfa) accelerate(id int) {
	d.states[id].tried = true
	if !d.partition() || len(d.classes) > maxAccelClasses {
		return
	}
	leaving, ok := d.leaving(id)
	if !ok {
		return
	}
	made := &accel{}
	some := false
	for reading := range made.needles {
		n := &made.needles[reading]
		if !d.needlesOf(n, reading, leaving) {
			n.n = -1
			continue
		}
		some = true
	}
	if some {
		d.states[id].accel = made
	}
}

// leaving reports, for each class, whether the state leaves itself on it. It reports false if a search cannot skip
// the characters that keep it, which is when they end a match that the character after them might not.
func (d *dfa) leaving(id int) ([]bool, bool) {
	current := &d.states[id]
	leaving := d.leavingBuf[:0]
	for range d.classes {
		leaving = append(leaving, true)
	}
	d.leavingBuf = leaving
	// The step at the needle then ends the match there, which the steps skipped would have done before it.
	if matched, _ := d.closure(id, current.kind); matched && !d.endsAlways(id) {
		return nil, false
	}
	if _, searching := d.closure(id, current.kind); searching != current.searching {
		return leaving, true
	}
	for class := endClass + 1; class < len(d.classes); class++ {
		info := d.classes[class]
		if info.kind != current.kind {
			continue
		}
		threads := d.scratch[:0]
		for _, pc := range d.buffer {
			if d.takes(pc, info.example) {
				threads = appendThread(threads, d.after(pc))
			}
		}
		d.scratch = threads
		leaving[class] = !slices.Equal(threads, current.threads)
	}
	return leaving, true
}

// endsAlways reports whether a match ends at the state before any character and at the edge.
func (d *dfa) endsAlways(id int) bool {
	kinds := uint(1) << kindEdge
	for _, info := range d.classes {
		kinds |= 1 << info.kind
	}
	for kind := range uint8(bitsPerByte) {
		if kinds&(1<<kind) == 0 {
			continue
		}
		if matched, _ := d.closure(id, kind); !matched {
			return false
		}
	}
	return true
}

// needlesOf fills n with the first units of the characters of the leaving classes in a reading, and reports false
// if there are too many or one is inside a character.
func (d *dfa) needlesOf(n *needles, reading int, leaving []bool) bool {
	for r := range rune(len(d.byte)) {
		if leaving[d.byte[r]] && !n.addRunes(reading, r, r) {
			return false
		}
	}
	for i, part := range d.high {
		last := rune(unicode.MaxRune)
		if i+1 < len(d.high) {
			last = d.high[i+1].lo - 1
		}
		if leaving[part.class] && !n.addRunes(reading, part.lo, last) {
			return false
		}
	}
	return true
}

// addRunes adds the first units of the characters from first to last.
func (n *needles) addRunes(reading int, first, last rune) bool {
	chars := runeRange{first, last}
	switch reading {
	case readLatin1:
		return n.addPart(chars, runeRange{0, unicode.MaxLatin1}, 0, 0)
	case readUTF16Units:
		return n.addPart(chars, runeRange{0, bmpMax}, 0, 0)
	case readUTF16:
		// A low surrogate is inside a pair, or stands alone where a needle would find it inside one.
		return !chars.overlaps(runeRange{lowMin, surrogateMax}) &&
			n.addPart(chars, runeRange{0, lowMin - 1}, 0, 0) &&
			n.addPart(chars, runeRange{surrogateMax + 1, bmpMax}, 0, 0) &&
			n.addPart(chars, runeRange{supplemental, unicode.MaxRune}, surrogateBit,
				surrogateMin-supplemental>>surrogateBit)
	}
	// A byte that is not UTF-8 is read as utf8.RuneError, and any byte can be one.
	if chars.overlaps(runeRange{utf8.RuneError, utf8.RuneError}) {
		return false
	}
	ok := n.addPart(chars, runeRange{0, utf8.RuneSelf - 1}, 0, 0) &&
		n.addPart(chars, runeRange{utf8.RuneSelf, twoByteMax}, twoShift, twoLead) &&
		n.addPart(chars, runeRange{twoByteMax + 1, surrogateMin - 1}, threeShift, threeLead) &&
		n.addPart(chars, runeRange{surrogateMax + 1, bmpMax}, threeShift, threeLead)
	if reading == readUTF8 {
		return ok && n.addPart(chars, runeRange{supplemental, unicode.MaxRune}, fourShift, fourLead)
	}
	// Read as code units, a character of 4 bytes is a high surrogate at its first byte and a low one inside it.
	return ok && !chars.overlaps(runeRange{lowMin, surrogateMax}) && n.addHighs(chars)
}

type runeRange struct{ first, last rune }

func (a runeRange) overlaps(b runeRange) bool { return a.first <= b.last && b.first <= a.last }

// addPart adds the units, r>>shift+base, of the characters that are in both chars and within.
func (n *needles) addPart(chars, within runeRange, shift uint, base rune) bool {
	first, last := max(chars.first, within.first), min(chars.last, within.last)
	if first > last {
		return true
	}
	first, last = first>>shift+base, last>>shift+base
	if last-first >= maxNeedles {
		return false
	}
	for u := first; u <= last; u++ {
		if !n.add(uint16(u)) { //nolint:gosec // a unit is at most 0xffff
			return false
		}
	}
	return true
}

// addHighs adds the lead bytes of the characters whose high surrogates are in chars.
func (n *needles) addHighs(chars runeRange) bool {
	first, last := max(chars.first, surrogateMin), min(chars.last, lowMin-1)
	if first > last {
		return true
	}
	return n.addPart(runeRange{highRune(first), highRune(last)}, runeRange{supplemental, unicode.MaxRune},
		fourShift, fourLead)
}

// highRune returns the least character whose high surrogate is h.
func highRune(h rune) rune { return supplemental + (h-surrogateMin)<<surrogateBit }

func (n *needles) add(u uint16) bool {
	if slices.Contains(n.units[:n.n], u) {
		return true
	}
	if n.n == maxNeedles {
		return false
	}
	n.units[n.n] = u
	n.n++
	return true
}

// partition splits the characters beyond the byte table into spans of one class each, once, and reports false if
// that cannot be done.
func (d *dfa) partition() bool {
	if d.parted != 0 {
		return d.parted > 0
	}
	d.parted = -1
	cuts := []rune{rune(len(d.byte)), unicode.MaxRune + 1}
	for _, pc := range d.consumers {
		inst := &d.code.Insts[pc]
		if d.backward {
			inst = &d.code.Insts[pc+1]
		}
		var ok bool
		if cuts, ok = d.cutInst(cuts, inst); !ok || len(cuts) > maxCuts {
			return false
		}
	}
	if t := d.code.Terminators; t >= 0 && d.kinds&kindTerminator != 0 {
		var ok bool
		if cuts, ok = cutSet(cuts, &d.code.Sets[t]); !ok || len(cuts) > maxCuts {
			return false
		}
	}
	d.spans(cuts)
	d.parted = 1
	return true
}

// spans makes a span from each cut beyond the byte table.
func (d *dfa) spans(cuts []rune) {
	slices.Sort(cuts)
	for i, lo := range cuts {
		if lo >= rune(len(d.byte)) && lo <= unicode.MaxRune && (i == 0 || lo != cuts[i-1]) {
			d.high = append(d.high, span{lo: lo, class: d.classify(lo)})
		}
	}
}

// cutInst adds where the characters that inst takes begin and end.
func (d *dfa) cutInst(cuts []rune, inst *Inst) ([]rune, bool) {
	switch inst.Op { //nolint:exhaustive // only the opcodes that consume one character come here
	case OpRune:
		return append(cuts, inst.Rune, inst.Rune+1), true
	case OpRuneFold:
		return cutOrbit(cuts, inst.Rune), true
	case OpClass:
		return cutSet(cuts, &d.code.Sets[inst.Arg])
	}
	return cuts, true
}

func cutOrbit(cuts []rune, r rune) []rune {
	cuts = append(cuts, r, r+1)
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		cuts = append(cuts, f, f+1)
	}
	return cuts
}

// cutSet adds where a set begins and ends to hold characters, and reports false if a set that folds case holds too
// many to go through.
func cutSet(cuts []rune, set *Set) ([]rune, bool) {
	size := 0
	for _, rg := range set.Ranges {
		cuts = append(cuts, rg.Lo, rg.Hi+1)
		size += int(rg.Hi - rg.Lo + 1)
	}
	if !set.Fold {
		return cuts, true
	}
	if size > maxFoldRunes {
		return cuts, false
	}
	for _, rg := range set.Ranges {
		for r := rg.Lo; r <= rg.Hi; r++ {
			cuts = cutOrbit(cuts, r)
		}
	}
	return cuts, true
}
