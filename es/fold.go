// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/compile"
	"github.com/tom96da/re7/internal/parse"
	"github.com/tom96da/re7/internal/ucd"
)

// canonicalize is ECMAScript's Canonicalize without the u flag, which compares uppercase code units.
func canonicalize(r rune) rune {
	// A character outside the Basic Multilingual Plane is two code units, neither of which has a case.
	if r > maxCodeUnit {
		return r
	}
	if _, multi := slices.BinarySearchFunc(ucd.MultiUpper(), r, compareRange); multi {
		return r
	}
	upper := unicode.ToUpper(r)
	if r >= utf8.RuneSelf && upper < utf8.RuneSelf {
		return r
	}
	return upper
}

const maxCodeUnit = 0xffff

//nolint:gochecknoglobals // not found for each pattern, which showed in the compile time
var lazyIrregular atomic.Pointer[ast.Irregular]

func irregular() *ast.Irregular {
	if known := lazyIrregular.Load(); known != nil {
		return known
	}
	lazyIrregular.CompareAndSwap(nil, compile.FindIrregular(canonicalize))
	return lazyIrregular.Load()
}

func compareRange(have ast.Range, r rune) int {
	switch {
	case have.Hi < r:
		return -1
	case have.Lo > r:
		return 1
	}
	return 0
}

// orbits are the characters that case folding makes the same. Only the characters that have a case variant are in them.
type orbits struct {
	cased   []rune   // In order.
	members [][]rune // For each of cased, all the characters of its orbit, in order.
}

//nolint:gochecknoglobals // built once, when a pattern first needs it
var (
	lazyOrbits     orbits
	lazyOrbitsOnce sync.Once
)

func orbitTable() *orbits {
	lazyOrbitsOnce.Do(func() {
		found := map[rune][]rune{}
		for _, cases := range unicode.CaseRanges {
			for r := rune(cases.Lo); r <= rune(cases.Hi); r++ { //nolint:gosec // a table holds code points
				record(found, r)
			}
		}
		lazyOrbits.cased = slices.Sorted(maps.Keys(found))
		for _, r := range lazyOrbits.cased {
			lazyOrbits.members = append(lazyOrbits.members, found[r])
		}
	})
	return &lazyOrbits
}

// record puts the orbit of r, if it is not alone, in found under every member.
func record(found map[rune][]rune, r rune) {
	if _, known := found[r]; known || unicode.SimpleFold(r) == r {
		return
	}
	members := orbitOf(r)
	// A member can have no case of its own, as the sharp s has none.
	for _, member := range members {
		found[member] = members
	}
}

func orbitOf(r rune) []rune {
	members := []rune{r}
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		members = append(members, f)
	}
	slices.Sort(members)
	return members
}

// fold returns the character that stands for the orbit of r.
func fold(r rune) rune {
	table := orbitTable()
	if i, found := slices.BinarySearch(table.cased, r); found {
		return table.members[i][0]
	}
	return r
}

// saturate adds to the ranges every character that case folding makes the same as one in them.
func saturate(ranges []ast.Range) []ast.Range {
	table := orbitTable()
	out := slices.Clone(ranges)
	for _, span := range ranges {
		for i, _ := slices.BinarySearch(table.cased, span.Lo); i < len(table.cased) && table.cased[i] <= span.Hi; i++ {
			for _, member := range table.members[i] {
				out = append(out, ast.Range{Lo: member, Hi: member})
			}
		}
	}
	return parse.Union(out)
}
