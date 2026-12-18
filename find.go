// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package re7

import (
	"github.com/tom96da/re7/internal/blocks"
	"github.com/tom96da/re7/internal/engine"
)

const (
	// A result that a caller keeps holds all of its block in memory.
	maxBlock    = 512
	blockGrowth = 2
)

// The methods here return what the method of the same name in Go's regexp returns, nil included.
// A group that took no part is nil, "" or -1 by the type of the result. A negative n means every match.
// How a pattern matches is up to its dialect.

func (re *Regexp) utf8() View[byte, byte] { return View[byte, byte]{re: re} }

func (re *Regexp) Match(b []byte) bool { return re.utf8().Match(b) }

func (re *Regexp) MatchString(s string) bool {
	// Avoids a call between the string and the engine.
	return engine.Match(&re.program, engine.Bytes(s), nil)
}

func (re *Regexp) Find(b []byte) []byte { return re.utf8().Find(b) }

// FindString gives "" for no match and for an empty one.
func (re *Regexp) FindString(s string) string {
	caps := re.FindStringIndex(s)
	if caps == nil {
		return ""
	}
	return s[caps[0]:caps[1]]
}

func (re *Regexp) FindIndex(b []byte) []int { return re.utf8().FindIndex(b) }

func (re *Regexp) FindStringIndex(s string) []int { return re.FindIndex(engine.Bytes(s)) }

func (re *Regexp) FindSubmatch(b []byte) [][]byte { return re.utf8().FindSubmatch(b) }

func (re *Regexp) FindStringSubmatch(s string) []string {
	return stringSubmatches(s, re.FindStringSubmatchIndex(s))
}

func (re *Regexp) FindSubmatchIndex(b []byte) []int { return re.utf8().FindSubmatchIndex(b) }

func (re *Regexp) FindStringSubmatchIndex(s string) []int {
	return re.FindSubmatchIndex(engine.Bytes(s))
}

func (re *Regexp) FindAll(b []byte, n int) [][]byte { return re.utf8().FindAll(b, n) }

func (re *Regexp) FindAllString(s string, n int) []string {
	out := blocks.NewItems[string]()
	engine.All(&re.program, engine.Bytes(s), n, func(caps []int) { out.Append(s[caps[0]:caps[1]]) }, nil)
	return out.Result()
}

func (re *Regexp) FindAllIndex(b []byte, n int) [][]int { return re.utf8().FindAllIndex(b, n) }

func (re *Regexp) FindAllStringIndex(s string, n int) [][]int {
	return re.FindAllIndex(engine.Bytes(s), n)
}

func (re *Regexp) FindAllSubmatch(b []byte, n int) [][][]byte { return re.utf8().FindAllSubmatch(b, n) }

func (re *Regexp) FindAllStringSubmatch(s string, n int) [][]string {
	out := blocks.NewItems[[]string]()
	engine.All(&re.program, engine.Bytes(s), n, func(caps []int) { out.Append(stringSubmatches(s, caps)) }, nil)
	return out.Result()
}

func (re *Regexp) FindAllSubmatchIndex(b []byte, n int) [][]int {
	return re.utf8().FindAllSubmatchIndex(b, n)
}

func (re *Regexp) FindAllStringSubmatchIndex(s string, n int) [][]int {
	return re.FindAllSubmatchIndex(engine.Bytes(s), n)
}

func matched[T byte | uint16](s []T, caps []int) []T {
	if caps == nil {
		return nil
	}
	// An append to the result must not write over s.
	return s[caps[0]:caps[1]:caps[1]]
}

func submatches[T byte | uint16](s []T, caps []int) [][]T {
	if caps == nil {
		return nil
	}
	out := make([][]T, len(caps)/engine.SlotsPerGroup)
	for i := range out {
		if start, end := caps[engine.SlotsPerGroup*i], caps[engine.SlotsPerGroup*i+1]; start >= 0 {
			out[i] = s[start:end:end]
		}
	}
	return out
}

func stringSubmatches(s string, caps []int) []string {
	if caps == nil {
		return nil
	}
	out := make([]string, len(caps)/engine.SlotsPerGroup)
	for i := range out {
		if start, end := caps[engine.SlotsPerGroup*i], caps[engine.SlotsPerGroup*i+1]; start >= 0 {
			out[i] = s[start:end]
		}
	}
	return out
}

// Avoids an allocation for each match.
func keep(block *[]int, caps []int) []int {
	if cap(*block)-len(*block) < len(caps) {
		*block = make([]int, 0, max(len(caps), min(blockGrowth*cap(*block), maxBlock)))
	}
	start := len(*block)
	*block = append(*block, caps...)
	// An append to the result must not write over the next one.
	return (*block)[start:len(*block):len(*block)]
}
