// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import (
	"sync"
	"unsafe"
)

// Program is a compiled pattern ready to be searched with, and safe for concurrent use. It has no
// exported field or method, as a user outside the module can do nothing with it.
type Program struct {
	code    *Code
	pool    sync.Pool // Pool of *Machine, so that matching does not allocate.
	longest bool      // Searches prefer the longest of the leftmost matches.
}

// Init fills p in place. A Program returned by value would need an allocation of its own.
func Init(p *Program, code *Code) {
	p.code = code
}

// NamedGroup is a name of groups, with the numbers of the groups that have it.
type NamedGroup struct {
	Name    string
	Numbers []int
}

// Find gives where the first group of the name that took part is in caps, or -1 for both positions.
func (g *NamedGroup) Find(caps []int) (int, int) {
	for _, number := range g.Numbers {
		if caps[SlotsPerGroup*number] >= 0 {
			return caps[SlotsPerGroup*number], caps[SlotsPerGroup*number+1]
		}
	}
	return -1, -1
}

// GroupNames are the names of the groups of a pattern that has a named group.
type GroupNames struct {
	ByNumber []string     // The name of each group by its number, which is empty for a group without one.
	Distinct []NamedGroup // The names without repeats, in the order of their first appearance.
}

// NewGroupNames reads the names of the groups, which are by group number.
func NewGroupNames(names []string) *GroupNames {
	var distinct []NamedGroup
	for number, name := range names {
		if name == "" {
			continue
		}
		i := 0
		for i < len(distinct) && distinct[i].Name != name {
			i++
		}
		if i == len(distinct) {
			distinct = append(distinct, NamedGroup{Name: name})
		}
		distinct[i].Numbers = append(distinct[i].Numbers, number)
	}
	return &GroupNames{ByNumber: names, Distinct: distinct}
}

// NamedGroups returns the distinct names of the groups in the order of their first appearance, which are not to be
// changed.
func NamedGroups(p *Program) []NamedGroup {
	if p.code.Names == nil {
		return nil
	}
	return p.code.Names.Distinct
}

// NumGroups does not count group 0.
func NumGroups(p *Program) int { return p.code.NumGroups }

// LiteralPrefix returns what every match starts with, as UTF-8, and whether that is all of the pattern.
func LiteralPrefix(p *Program) (string, bool) { return p.code.Prefix, p.code.Literal }

// SetLongest makes the searches of p prefer the longest of the leftmost matches.
func SetLongest(p *Program) { p.longest = true }

// Names returns the names by group number, which are not to be changed, or nil if no group is named.
func Names(p *Program) []string {
	if p.code.Names == nil {
		return nil
	}
	return p.code.Names.ByNumber
}

// A choice of the encoding at run time would link the code of every encoding into each program.

// Match reports whether s contains a match anywhere.
func Match[T Unit](p *Program, s []T, checkpoint func()) bool {
	m := p.acquire(checkpoint)
	// Avoids looking for the longest match, as whether there is one is the same.
	m.longest = false
	ok := Exec(p.code, m, s, 0)
	p.pool.Put(m)
	return ok
}

// AppendSubmatchIndex appends to dst the start and end of the leftmost match at from or later and of
// each group, and reports whether there is a match. Without one dst is returned as it was.
func AppendSubmatchIndex[T Unit](dst []int, p *Program, s []T, from int, checkpoint func()) ([]int, bool) {
	return appendCaps(dst, p, s, from, SlotsPerGroup*(p.code.NumGroups+1), checkpoint)
}

// SubmatchIndex returns the start and end of the leftmost match at from or later and of each group,
// or nil.
func SubmatchIndex[T Unit](p *Program, s []T, from int, checkpoint func()) []int {
	out, _ := appendCaps(nil, p, s, from, SlotsPerGroup*(p.code.NumGroups+1), checkpoint)
	return out
}

// Index returns the start and end of the leftmost match at from or later, or nil.
func Index[T Unit](p *Program, s []T, from int, checkpoint func()) []int {
	out, _ := appendCaps(nil, p, s, from, SlotsPerGroup, checkpoint)
	return out
}

func appendCaps[T Unit](dst []int, p *Program, s []T, from, n int, checkpoint func()) ([]int, bool) {
	m := p.acquire(checkpoint)
	defer p.pool.Put(m)
	if !Exec(p.code, m, s, from) {
		return dst, false
	}
	return append(dst, m.Caps()[:n]...), true
}

// Bytes reads s as bytes without copying it.
func Bytes(s string) []byte {
	// A copy would allocate, and matching neither changes nor keeps its input.
	return unsafe.Slice(unsafe.StringData(s), len(s)) //nolint:gosec // the bytes are only read
}

func Latin1Text[E Unit]() bool { return isLatin1[E]() }

// Units reads s as the units of E. E and S are of one size.
func Units[E Unit, S byte | uint16](s []S) []E {
	// A copy would allocate, and the two types have the same layout.
	return *(*[]E)(unsafe.Pointer(&s)) //nolint:gosec // the units are only read
}

// acquire takes a machine for one call, reset as a machine is that a panic of a checkpoint stopped in the middle of a
// search, and with the checkpoint of this call or none.
func (p *Program) acquire(checkpoint func()) *Machine {
	m, ok := p.pool.Get().(*Machine)
	if !ok {
		m = NewMachine(p.code)
	}
	m.longest = p.longest
	m.target = anyEnd
	m.checkpoint, m.left = checkpoint, checkpointEvery
	m.handed = false
	return m
}

// All calls yield with the caps of each successive match in s, at most limit of them unless limit is
// negative. The slice is only valid during the call.
func All[T Unit](p *Program, s []T, limit int, yield func(caps []int), checkpoint func()) {
	m := p.acquire(checkpoint)
	defer p.pool.Put(m)
	// Latin-1 has no character that is two code units.
	if p.code.CodeUnits && !isLatin1[T]() {
		successive[codeUnits](p.code, m, s, limit, yield)
		return
	}
	successive[codePoints](p.code, m, s, limit, yield)
}

func successive[M mode, T Unit](p *Code, m *Machine, s []T, limit int, yield func(caps []int)) {
	m.begin(p, len(s))
	for pos, previousEnd := 0, unset; limit != 0; {
		if m.checkpoint != nil {
			m.count()
		}
		m.rearm(p, pos, len(s))
		if !search[M](p, m, s, pos) {
			break
		}
		start, end := m.caps[0], m.caps[1]
		pos = end
		counts := true
		if start == end {
			counts = p.EmptyAfterMatch || start != previousEnd
			// A search from end would find the same empty match again.
			_, width := next[M](s, end)
			pos += max(width, 1)
		}
		previousEnd = end
		if counts {
			yield(m.caps)
			limit--
		}
	}
}

// Searcher returns a search of s for the leftmost match at from or later, and a function that ends it. From one
// call to the next, from is not to go back. The slice that the search returns is only valid until the next call.
func Searcher[T Unit](p *Program, s []T, checkpoint func()) (func(from int) []int, func()) {
	m := p.acquire(checkpoint)
	// Avoids a new search for each match, which would start again with an allowance that grows with the text.
	m.begin(p.code, len(s))
	find := search[codePoints, T]
	// Latin-1 has no character that is two code units.
	if p.code.CodeUnits && !isLatin1[T]() {
		find = search[codeUnits, T]
	}
	slots := SlotsPerGroup * (p.code.NumGroups + 1)
	next := func(from int) []int {
		if m.checkpoint != nil {
			m.count()
		}
		m.rearm(p.code, from, len(s))
		if !find(p.code, m, s, from) {
			return nil
		}
		return m.caps[:slots]
	}
	return next, func() { p.pool.Put(m) }
}

// Step returns the position after the character at pos. At the end it is one past pos.
func Step[T Unit](p *Program, s []T, pos int) int {
	// Latin-1 has no character that is two code units.
	if p.code.CodeUnits && !isLatin1[T]() {
		_, width := next[codeUnits](s, pos)
		return pos + max(width, 1)
	}
	_, width := next[codePoints](s, pos)
	return pos + max(width, 1)
}

// AppendSubmatchIndexAt is AppendSubmatchIndex for a match that starts at pos and nowhere else.
func AppendSubmatchIndexAt[T Unit](dst []int, p *Program, s []T, pos int, checkpoint func()) ([]int, bool) {
	m := p.acquire(checkpoint)
	defer p.pool.Put(m)
	if !ExecAt(p.code, m, s, pos) {
		return dst, false
	}
	return append(dst, m.Caps()...), true
}
