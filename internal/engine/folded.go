// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"encoding/binary"
	"math"
	"slices"
	"sync/atomic"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// Folded is the characters that every match starts with, for each place the characters that can stand there, and where
// the program goes on after them.
type Folded struct {
	// The characters that can stand at each place.
	Sets [][]rune
	// Whole tells that a match is the characters of the places and nothing else, and that there is no group.
	Whole bool
	// For each place, which of the ASCII characters can stand there, so that most of the characters of a text are
	// told without going through a set.
	ascii [][2]uint64
	// What a search of each reading looks for, made at its first use.
	firsts [readings]atomic.Pointer[foldedFirsts]
	// The place that the last search of any text settled on, plus one, with settledBit if it was settled, so that the
	// next search of a text like it does not have to find out again. Zero before one has.
	hint atomic.Uint32
	// The instruction after those that take the characters of the places, or 0 if the program does not start with
	// those.
	tail int
	// The instruction after the last save or assertion among the instructions of the places.
	setup int
}

// settledBit is set in the hint of a Folded if the place was settled on.
const settledBit = 1 << 16

// foldedFirsts is what a search of one reading looks for.
type foldedFirsts struct {
	// For each place, its first units, or with n of -1 if it has more than maxNeedles of them, or if a place before
	// it has one of them, which would let a hit be inside what comes before another.
	needles []needles
	// The words of the places, if words can test them.
	words []foldWord
	// Avoids arguments of the test of a hit spilling out of the registers.
	places *Folded
}

// foldChoice is the place whose first units a search of one text looks for. It begins with the first place, as that
// costs nothing to choose, and another is chosen from the text only where the first units that are looked for turn out
// to be common.
type foldChoice struct {
	place    int
	switches int
	text     textKey // The text that it was made for.
	settled  bool    // The place is the best that the text showed, or there is no better one.
	gaveUp   bool
}

// A search looks at foldedFalse hits that are not matches, and thinks again about the place if they are less than
// foldedSparse units apart, and gives the place up if they are less than denseGap apart. It chooses another place at
// most maxSwitches times in a text.
const (
	foldedFalse  = 32
	foldedSparse = 64
	maxSwitches  = 2
)

// What a look for the place ends with.
const (
	tripNone = iota
	tripDense
	tripVeryDense
)

// foldedPlaces returns the places of the first characters, which are found once.
func (p *Code) foldedPlaces() *Folded {
	if known := p.Plan.places.Load(); known != nil {
		return known
	}
	sets, whole := p.Plan.Later.Folded()
	made := newFolded(sets, whole)
	made.tail, made.setup = tailOf(p, sets)
	p.Plan.places.CompareAndSwap(nil, made)
	return p.Plan.places.Load()
}

func newFolded(sets [][]rune, whole bool) *Folded {
	f := &Folded{Sets: sets, Whole: whole, ascii: make([][2]uint64, len(sets))}
	for place, set := range sets {
		for _, r := range set {
			if r < utf8.RuneSelf {
				f.ascii[place][r/wordBits] |= 1 << (r % wordBits)
			}
		}
	}
	return f
}

// tailOf returns the instruction after those that take the characters of the places, and the instruction after the
// last save or assertion among them, or zeros if the program does not start with these or one of them does not take
// every character of its place. As nothing before them branches, a run goes on from there as it would from the start.
func tailOf(p *Code, sets [][]rune) (int, int) {
	if len(sets) == 0 {
		return 0, 0
	}
	setup, place := 0, 0
	for pc := range p.Insts {
		switch inst := &p.Insts[pc]; inst.Op { //nolint:exhaustive // any other ends the instructions of the places
		case OpSave, OpAssert:
			setup = pc + 1
		case OpRune, OpRuneFold, OpClass:
			// A run from the tail does not test these characters again.
			for _, r := range sets[place] {
				if !p.accepts(inst, r) {
					return 0, 0
				}
			}
			place++
			if place == len(sets) {
				return pc + 1, setup
			}
		default:
			return 0, 0
		}
	}
	return 0, 0
}

// stands reports whether r is one of the characters that can stand at a place.
func (f *Folded) stands(place int, r rune) bool {
	// Avoids going through the set for an ASCII character, as most characters of most text are.
	if r < utf8.RuneSelf {
		return f.ascii[place][r/wordBits]&(1<<(r%wordBits)) != 0
	}
	return slices.Contains(f.Sets[place], r)
}

// firstsIn returns what a search of a reading looks for, which is made once.
func (f *Folded) firstsIn(reading int) *foldedFirsts {
	if known := f.firsts[reading].Load(); known != nil {
		return known
	}
	made := &foldedFirsts{places: f}
	// UTF-8 read as units has no places, as a character that is not a unit cannot be told from the units inside it.
	if reading != readUTF8Units {
		made.needles = make([]needles, len(f.Sets))
		var before []uint16
		for i, set := range f.Sets {
			var these []uint16
			made.needles[i], these = placeNeedles(set, reading, before)
			before = append(before, these...)
		}
		made.words = foldWords(f.Sets, reading)
	}
	f.firsts[reading].CompareAndSwap(nil, made)
	return f.firsts[reading].Load()
}

// placeNeedles returns the first units of the characters of a place, with n of -1 if there are too many or one of them
// is among those of the places before it, and all of the first units.
func placeNeedles(set []rune, reading int, before []uint16) (needles, []uint16) {
	var n needles
	var all []uint16
	for _, r := range set {
		unit, ok := firstUnitOf(r, reading)
		if !ok {
			continue
		}
		all = append(all, unit)
		if slices.Contains(before, unit) || n.n >= 0 && !n.add(unit) {
			n.n = -1
		}
	}
	return n, all
}

// firstUnitOf returns the first unit of r in a reading, and false if a text of the reading cannot have r. The
// characters of the places are those of a literal, which is never U+FFFD or half of a pair, as addRunes does not
// take them.
func firstUnitOf(r rune, reading int) (uint16, bool) {
	var one needles
	if !one.addRunes(reading, r, r) || one.n == 0 {
		return 0, false
	}
	return one.units[0], true
}

const caseBit = 0x20

// foldWord matches a word of the text if it equals want once the bits of ignore are set and it is masked by keep. A
// unit that is not ASCII, at high, leaves the word unable to tell if it is the first or last unit of a character.
type foldWord struct{ ignore, keep, want, high, first, last uint64 }

// foldWords returns nil unless the ASCII characters of each place are one, or two that differ in caseBit, and its
// other characters have one first unit and one last unit.
func foldWords(sets [][]rune, reading int) []foldWord {
	lanes := lanesIn(reading == readUTF16 || reading == readUTF16Units)
	size := wordBits / lanes
	words := make([]foldWord, (len(sets)+lanes-1)/lanes)
	lane := uint64(1)<<size - 1
	for place, set := range sets {
		ignore, want, ok := asciiLane(set)
		first, last, alike := otherEnds(set, reading)
		if !ok || !alike {
			return nil
		}
		shift, word := uint(place%lanes*size), &words[place/lanes]
		word.ignore |= ignore << shift
		word.keep |= lane << shift
		word.want |= want << shift
		if first != 0 {
			word.high |= (lane &^ (utf8.RuneSelf - 1)) << shift
			word.first |= first << shift
			word.last |= last << shift
		}
	}
	return words
}

// asciiLane returns false unless the ASCII characters of set are one, or two that differ in caseBit.
func asciiLane(set []rune) (uint64, uint64, bool) {
	var first, ignore rune
	n := 0
	for _, r := range set {
		if r >= utf8.RuneSelf {
			continue
		}
		n++
		switch {
		case n == 1:
			first = r
		case n == 2 && r^first == caseBit:
			ignore = caseBit
		default:
			return 0, 0, false
		}
	}
	return uint64(ignore), uint64(first | ignore), n > 0 //nolint:gosec // ASCII
}

// otherEnds returns false if the characters of set that are not ASCII differ in their first or last units.
func otherEnds(set []rune, reading int) (uint64, uint64, bool) {
	var first, last uint64
	for _, r := range set {
		if r < utf8.RuneSelf {
			continue
		}
		start, end, ok := endUnitsOf(r, reading)
		switch {
		case !ok:
		case first == 0:
			first, last = start, end
		case start != first || end != last:
			return 0, 0, false
		}
	}
	return first, last, true
}

// endUnitsOf returns false if a text of the reading cannot have r.
func endUnitsOf(r rune, reading int) (uint64, uint64, bool) {
	switch reading {
	case readLatin1:
		return uint64(r), uint64(r), r <= unicode.MaxLatin1 //nolint:gosec // a character
	case readUTF16, readUTF16Units:
		if r <= bmpMax {
			return uint64(r), uint64(r), true //nolint:gosec // a character
		}
		high, low := utf16.EncodeRune(r)
		return uint64(high), uint64(low), true //nolint:gosec // surrogates
	}
	var units [utf8.UTFMax]byte
	n := utf8.EncodeRune(units[:], r)
	return uint64(units[0]), uint64(units[n-1]), true
}

func lanesIn(wide bool) int {
	if wide {
		return wordBits / (unitBytes * bitsPerByte)
	}
	return wordBits / bitsPerByte
}

// first returns the first place that can be looked for, or -1.
func (f *foldedFirsts) first() int {
	for place := range f.needles {
		if f.needles[place].n >= 0 {
			return place
		}
	}
	return -1
}

// choose returns the place that has the fewest first units in a text, which histogram counts by their low bytes, or
// -1 if no place can be looked for.
func (f *foldedFirsts) choose(histogram *[256]int) int {
	best, fewest := -1, math.MaxInt
	for place := range f.needles {
		n := &f.needles[place]
		if n.n < 0 {
			continue
		}
		count := 0
		for _, u := range n.units[:n.n] {
			count += histogram[uint8(u)] //nolint:gosec // the low byte
		}
		if count < fewest {
			best, fewest = place, count
		}
	}
	return best
}

// histogramBefore counts the low bytes of the units of s that come before end, at most sampleUnits of them and not
// from before from.
func histogramBefore[T Unit](s []T, from, end int) *[256]int {
	var histogram [256]int
	for _, u := range s[max(from, end-sampleUnits):end] {
		histogram[uint8(value(u))]++ //nolint:gosec // the low byte
	}
	return &histogram
}

// rethink chooses the place again from the units that were looked through, after a look found many hits that were
// not matches, and reports whether it is another place.
func (c *foldChoice) rethink(firsts *foldedFirsts, histogram *[256]int, trip int) bool {
	best := firsts.choose(histogram)
	c.settled = true
	switch {
	case best >= 0 && best != c.place && c.switches < maxSwitches:
		c.place = best
		c.switches++
		return true
	case trip == tripVeryDense:
		c.gaveUp = true
	}
	return false
}

// searchFolded looks for the first units of a place of the first characters, and tries a match at the start that the
// characters around each hit give.
func searchFolded[M mode, T Unit](p *Code, m *Machine, s []T, from int) bool {
	places := p.foldedPlaces()
	firsts := places.firstsIn(readingOf[M, T]())
	c := &m.fold
	// Avoids choosing a place for a text so short that a try at each first character is as quick.
	if firsts.first() < 0 || len(s)-from <= shortText || c.gaveUp {
		return searchScan[M](p, m, s, from)
	}
	// Avoids a try at each position when what every match contains is not there.
	if p.Required != "" && !has(m, p, s, from) {
		return false
	}
	if key := keyOf(s); c.text != key {
		*c = places.startOf(firsts, key)
	}
	if found, ok := lookFoldedUntilSettled[M](p, m, s, from, places, firsts, c); ok {
		return found
	}
	return searchScan[M](p, m, s, from)
}

// startOf returns the choice that a search of a text begins with, which is the place that the last search settled on if
// it can be looked for in the reading, and the first place that can be otherwise.
func (f *Folded) startOf(firsts *foldedFirsts, text textKey) foldChoice {
	if hint := f.hint.Load(); hint != 0 {
		if place := int(hint&^settledBit) - 1; place < len(firsts.needles) && firsts.needles[place].n >= 0 {
			return foldChoice{place: place, settled: hint&settledBit != 0, text: text}
		}
	}
	return foldChoice{place: firsts.first(), text: text}
}

// remember keeps the place of c for the next search.
func (f *Folded) remember(c *foldChoice) {
	hint := uint32(c.place + 1) //nolint:gosec // a place is a few
	if c.settled {
		hint |= settledBit
	}
	f.hint.Store(hint)
}

// lookFoldedUntilSettled looks for the place, and thinks again about it where the hits that are not matches come close
// together, and reports false in its second result if the place is given up and the search is to go on as it would
// without it.
func lookFoldedUntilSettled[M mode, T Unit](
	p *Code, m *Machine, s []T, from int, places *Folded, firsts *foldedFirsts, c *foldChoice,
) (bool, bool) {
	pos := from + c.place
	for {
		found, trip, resume := lookFolded[M](p, m, s, from, pos, firsts, c)
		if trip == tripNone {
			return found, true
		}
		switched := c.rethink(firsts, histogramBefore(s, from, resume), trip)
		places.remember(c)
		if c.gaveUp {
			return false, false
		}
		if pos = resume; switched {
			pos = from + c.place
		}
	}
}

// lookFolded looks for the first units of the place from pos on, and ends with a trip where the hits that are not
// matches come close together, at the position after the last of them.
func lookFolded[M mode, T Unit](
	p *Code, m *Machine, s []T, from, pos int, firsts *foldedFirsts, c *foldChoice,
) (bool, int, int) {
	n, place := &firsts.needles[c.place], c.place
	window, fails, since := firstWindow, 0, pos
	// A hit is never inside what comes before another, so the starts are in the order of the hits.
	for pos < len(s) {
		if m.checkpoint != nil {
			m.count()
		}
		hit := seekIn(m, s, pos, n, window)
		if hit >= len(s) {
			return false, tripNone, 0
		}
		if foldedMatch[M](p, m, s, firsts, hit, place, from) {
			return true, tripNone, 0
		}
		window = min(max(hit-pos+1, firstWindow), lastWindow)
		pos = hit + 1
		fails++
		if fails >= foldedFalse {
			switch span := pos - since; {
			case span < fails*denseGap:
				return false, tripVeryDense, pos
			case !c.settled && span < fails*foldedSparse:
				return false, tripDense, pos
			}
			fails, since = 0, pos
		}
	}
	return false, tripNone, 0
}

// seekIn is seekHinted, which with a checkpoint looks in windows of scanWindow units and calls it between them.
func seekIn[T Unit](m *Machine, s []T, pos int, n *needles, window int) int {
	if m.checkpoint == nil || len(s)-pos <= scanWindow {
		return seekHinted(s, pos, n, window)
	}
	for {
		end := min(len(s), pos+scanWindow)
		if at := seekHinted(s[:end], pos, n, window); at < end {
			return at
		}
		if end == len(s) {
			return len(s)
		}
		pos = end
		m.checkpoint()
	}
}

// foldedMatch reports whether a match has the given place at hit and starts at from or later, and leaves its positions
// in m.caps. The characters around the hit are tested before a run is, as most hits are not a match.
func foldedMatch[M mode, T Unit](p *Code, m *Machine, s []T, firsts *foldedFirsts, hit, place, from int) bool {
	places := firsts.places
	// Avoids reading the characters one by one where they are ASCII, as most characters of most text are.
	if words := firsts.words; words != nil {
		if end, told := foldedByWords(words, s, hit, place, len(places.Sets)); told {
			// Avoids a wider frame for the test below, where a literal without words is tested.
			return end >= 0 && foldedFound[M](p, m, s, places, hit-place, end)
		}
	}
	end := foldedAfter[M](places, s, hit, place)
	if end < 0 {
		return false
	}
	start := hit
	// Avoids a call for the first place, which has nothing before it.
	if place > 0 {
		if start = foldedBefore[M](places, s, hit, place, from); start < 0 {
			return false
		}
	}
	return foldedFound[M](p, m, s, places, start, end)
}

func foldedFound[M mode, T Unit](p *Code, m *Machine, s []T, places *Folded, start, end int) bool {
	// Avoids a run that would test the characters again where they are all of a match.
	if places.Whole {
		m.caps[0], m.caps[1] = start, end
		return true
	}
	if places.tail == 0 {
		return run[M](m, p, s, start)
	}
	return runTail[M](m, p, s, places, start, end)
}

// runTail tries a match at start, whose places end at end, from the instruction after those of the places, which the
// search has tested.
func runTail[M mode, T Unit](m *Machine, p *Code, s []T, places *Folded, start, end int) bool {
	if m.checkpoint != nil {
		m.count()
	}
	// Once the DFAs have taken over they answer the run, and there is no run of the program to go on in.
	if p.Counted && m.learned.oracle.on {
		return runCounted[M](m, p, s, start)
	}
	// The run that follows takes these up at once, so that a panic of a checkpoint cannot leave them in the machine.
	m.part = int32(places.tail)   //nolint:gosec // below the limit on instructions
	m.setup = int32(places.setup) //nolint:gosec // below the limit on instructions
	m.placesEnd = end
	// Avoids a one-pass run, which would test the places again, and counting backtracks for a program that cannot take
	// long to fail.
	if !p.Counted {
		return execute[M, uncounted](m, p, s, start)
	}
	return runCounted[M](m, p, s, start)
}

// foldedAfter returns where the characters of the places from the given one on end, if they start at hit and are among
// those that can stand at their places, and -1 otherwise.
func foldedAfter[M mode, T Unit](places *Folded, s []T, hit, place int) int {
	end := hit
	for i := place; i < len(places.Sets); i++ {
		// Avoids a call to decode ASCII.
		if end < len(s) && value(s[end]) < utf8.RuneSelf {
			if !places.stands(i, value(s[end])) {
				return -1
			}
			end++
			continue
		}
		r, w := next[M](s, end)
		if w == 0 || !places.stands(i, r) {
			return -1
		}
		end += w
	}
	return end
}

// foldedBefore returns where the characters of the places before the given one start, if they end at hit, are among
// those that can stand at their places and start at from or later, and -1 otherwise.
func foldedBefore[M mode, T Unit](places *Folded, s []T, hit, place, from int) int {
	start := hit
	for i := place - 1; i >= 0; i-- {
		if start <= from {
			return -1
		}
		r, w := prev[M](s, start)
		if start-w < from || !places.stands(i, r) {
			return -1
		}
		start -= w
	}
	return start
}

// foldedByWords returns where the places end, or -1 if they do not stand there. The second result is false where the
// words cannot tell.
func foldedByWords[T Unit](words []foldWord, s []T, hit, place, length int) (int, bool) {
	lanes := lanesIn(isUTF16[T]())
	start := hit - place
	if len(s)-start < len(words)*lanes {
		return 0, false
	}
	ones := ^uint64(0) / (1<<(wordBits/lanes) - 1)
	tops := ones << (wordBits/lanes - 1)
	at := max(place-1, 0) / lanes
	// Avoids reading every word before the hit, leaving none unread that could move the places before a difference.
	for k := range words {
		i := at + k
		if i >= len(words) {
			i = len(words) - 1 - k
		}
		word, textWord := &words[i], wordAt(s, start+i*lanes)
		// Avoids looking for the first and last units where no unit at a place that has them is not ASCII.
		if textWord&word.high != 0 && word.mayMove(textWord, ones, tops) {
			return 0, false
		}
		if (textWord|word.ignore)&word.keep != word.want {
			return -1, true
		}
	}
	return start + length, true
}

func (word *foldWord) mayMove(textWord, ones, tops uint64) bool {
	return (zeroLanes(textWord^word.first, ones, tops)|zeroLanes(textWord^word.last, ones, tops))&word.high != 0
}

// zeroLanes returns the top bit of each lane of x that is 0, and of some lanes above one, where ones and tops have a 1
// and the top bit in each lane.
func zeroLanes(x, ones, tops uint64) uint64 {
	return (x - ones) &^ x & tops
}

// wordAt returns the units of s from pos on that a word holds, the first in its lowest bits.
func wordAt[T Unit](s []T, pos int) uint64 {
	if isUTF16[T]() {
		u := asUnits(s[pos : pos+4])
		return uint64(u[0]) | uint64(u[1])<<16 | uint64(u[2])<<32 | uint64(u[3])<<48
	}
	return binary.LittleEndian.Uint64(utf8Bytes(s[pos:]))
}
