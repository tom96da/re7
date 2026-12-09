// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"slices"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/compile"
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
