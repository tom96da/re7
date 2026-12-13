// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

//go:build amd64 && goexperiment.simd && !go1.28

package engine

import (
	"simd/archsimd"
	"slices"
)

// A fingerprint tells the places of a text where a needle can start by the first few bytes there, looked up a vector
// at a time by their low and high halves. The ways that the needles begin are spread over eight buckets, one bit each,
// and a byte passes at an offset for a bucket where both of its halves have the bit at that offset.
type fingerprint struct {
	// By offset, the buckets of each half of a byte, twice over, as a lookup reads within each half of the vector.
	lo, hi  [fingerBytes][vectorBytes]byte
	offsets [fingerBytes]int // Where the bytes looked up are from a place, those beyond bytes repeating the last.
	bytes   int              // How many offsets have tables of their own.
}

const (
	fingerBytes = 3
	vectorBytes = 32
	buckets     = 8
	halfValues  = 16
	halfBits    = 4
	maxByte     = 0xff
)

// Avoids a fingerprint that lets through so many places that looking at them costs more than reading the text.
const maxPass = 1.0 / 16

// fingerprint returns nil where the needles are too short or the fingerprint would let through too many places.
// It reads the paths of the needles before the next states that they leave out are filled in.
func (b *builder) fingerprint() *fingerprint {
	width := 1
	if b.form == formUTF16 {
		width = unitBytes
	}
	shortest := b.shortest()
	if shortest == 0 {
		return nil
	}
	made := &fingerprint{}
	made.choose(shortest, width)
	members := make([][]uint16, len(b.sizes))
	for unit, class := range b.classes {
		if class != 0 {
			members[class] = append(members[class], uint16(unit))
		}
	}
	paths := b.paths(0, min(fingerBytes, shortest), nil, nil)
	for i, path := range paths {
		made.mark(path, members, width, byte(1)<<(i*buckets/len(paths)))
	}
	if made.pass() > maxPass {
		return nil
	}
	for j := range made.bytes {
		copy(made.lo[j][halfValues:], made.lo[j][:halfValues])
		copy(made.hi[j][halfValues:], made.hi[j][:halfValues])
	}
	// Lets every byte through at the offsets beyond made.bytes, which are looked up as well.
	for j := made.bytes; j < fingerBytes; j++ {
		for i := range vectorBytes {
			made.lo[j][i], made.hi[j][i] = maxByte, maxByte
		}
	}
	return made
}

// In UTF-16, choose takes the low bytes of the first units, which tell apart more of most text than the high bytes, and
// then the high byte of the first unit.
func (f *fingerprint) choose(shortest, width int) {
	f.bytes = min(fingerBytes, shortest*width)
	for j := range f.offsets {
		f.offsets[j] = min(j, f.bytes-1)
	}
	if width == 1 {
		return
	}
	units := min(fingerBytes, shortest)
	for j := range units {
		f.offsets[j] = j * width
	}
	for j := units; j < fingerBytes; j++ {
		f.offsets[j] = 1
	}
}

func (b *builder) shortest() int {
	shortest := int32(-1)
	for state, first := range b.first {
		if first >= 0 && (shortest < 0 || b.depth[state] < shortest) {
			shortest = b.depth[state]
		}
	}
	return int(max(shortest, 0))
}

// paths appends the classes of each way from state that is depth units long, in an order where those that share a
// start are next to each other.
func (b *builder) paths(state uint32, depth int, path []uint16, out [][]uint16) [][]uint16 {
	if len(path) == depth {
		return append(out, slices.Clone(path))
	}
	stride := len(b.sizes)
	for class, child := range b.next[int(state)*stride : (int(state)+1)*stride] {
		if child != 0 {
			out = b.paths(child, depth, append(path, uint16(class)), out)
		}
	}
	return out
}

func (f *fingerprint) mark(path []uint16, members [][]uint16, width int, bucket byte) {
	for j := range f.bytes {
		at := f.offsets[j]
		for _, unit := range members[path[at/width]] {
			v := byte(unit >> (bitsPerByte * (at % width))) //nolint:gosec // one byte of the unit
			f.lo[j][v%halfValues] |= bucket
			f.hi[j][v>>halfBits] |= bucket
		}
	}
}

// pass returns the largest share of places that the fingerprint lets through in a text of uniformly random bytes, of
// printable ASCII characters and of small ASCII letters, the last two being closer to most text.
func (f *fingerprint) pass() float64 {
	return max(f.passIn(0, maxByte), f.passIn(' ', '~'), f.passIn('a', 'z'))
}

func (f *fingerprint) passIn(least, most int) float64 {
	total := 0.0
	for bucket := range buckets {
		bit := byte(1) << bucket
		share := 1.0
		for j := range f.bytes {
			passed := 0
			for v := least; v <= most; v++ {
				if f.lo[j][v%halfValues]&f.hi[j][v>>halfBits]&bit != 0 {
					passed++
				}
			}
			share *= float64(passed) / float64(most-least+1)
		}
		total += share
	}
	return total
}

// fingerprintIfUsed returns the fingerprint of the needles of b, or nil where the search does not look one up.
func fingerprintIfUsed(b *builder) *fingerprint {
	// Avoids checking AVX2 at each search, as a search looks up a fingerprint only where there is one.
	if !archsimd.X86.AVX2() {
		return nil
	}
	return b.fingerprint()
}

// leftmostStart returns -1 if no needle starts at pos or later.
func leftmostStart[T Unit](auto *automaton, s []T, pos int) int {
	// Avoids reading each unit through the automaton where most of the text has no place that a needle can start at.
	if auto.fingerprint != nil {
		return leftmostPrinted(auto, s, pos)
	}
	return leftmostRead(auto, s, pos)
}

// Avoids looking up places that the fingerprint lets through where no needle starts, once there are more than fewMisses
// of them and fewer than missSpacing units between them on average, as reading each unit is cheaper there.
const (
	fewMisses   = 4
	missSpacing = 16
)

func leftmostPrinted[T Unit](auto *automaton, s []T, pos int) int {
	f := auto.fingerprint
	b, width := unitBytesOf(s)
	if len(b) < vectorBytes+f.reach() {
		return leftmostRead(auto, s, pos)
	}
	from := pos
	for misses := 1; ; misses++ {
		at := findPrint(b, pos*width, f, width)
		if at < 0 {
			return -1
		}
		start := at / width
		if startsAt(auto, s, start) {
			return start
		}
		pos = start + 1
		if misses > fewMisses && misses*missSpacing > pos-from {
			return leftmostRead(auto, s, pos)
		}
	}
}

func startsAt[T Unit](auto *automaton, s []T, start int) bool {
	state, depth := auto.root, int32(0)
	for pos := start; pos < len(s); pos++ {
		state = auto.next[int(state)+classOf(auto, s[pos])]
		row := int(state) / auto.stride
		// No needle that starts at start goes on with the unit where the state has read fewer.
		if auto.depth[row] != depth+1 {
			return false
		}
		if auto.first[row] >= 0 {
			return true
		}
		depth++
	}
	return false
}

func (f *fingerprint) reach() int {
	return slices.Max(f.offsets[:])
}

// findPrint returns where the first place at from or later is that f lets through, or -1. The fingerprint is looked
// up only where it can read a whole vector at each offset, so b has at least vectorBytes+f.reach() bytes.
func findPrint(b []byte, from int, f *fingerprint, width int) int {
	at := findPrintIn(b, from, f, width)
	// Keeps the code that follows from paying for the upper halves of the vector registers.
	archsimd.ClearAVXUpperBits()
	return at
}
