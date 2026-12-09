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
	prog *Prog
	pool sync.Pool // Pool of *Machine, so that matching does not allocate.
}

// Init fills p in place. A Program returned by value would need an allocation of its own.
func Init(p *Program, prog *Prog) { p.prog = prog }

// NumGroups does not count group 0.
func NumGroups(p *Program) int { return p.prog.NumGroups }

// Names returns the names by group number, which are not to be changed, or nil if no group is named.
func Names(p *Program) []string {
	if p.prog.names == nil {
		return nil
	}
	return *p.prog.names
}

// A choice of the encoding at run time would link the code of every encoding into each program.

// Match reports whether s contains a match anywhere.
func Match[T Unit](p *Program, s []T) bool {
	m := p.acquire()
	ok := Exec(p.prog, m, s, 0)
	p.pool.Put(m)
	return ok
}

// AppendSubmatchIndex appends to dst the start and end of the leftmost match at from or later and of
// each group, and reports whether there is a match. Without one dst is returned as it was.
func AppendSubmatchIndex[T Unit](dst []int, p *Program, s []T, from int) ([]int, bool) {
	return appendCaps(dst, p, s, from, slotsPerGroup*(p.prog.NumGroups+1))
}

// SubmatchIndex returns the start and end of the leftmost match at from or later and of each group,
// or nil.
func SubmatchIndex[T Unit](p *Program, s []T, from int) []int {
	out, _ := appendCaps(nil, p, s, from, slotsPerGroup*(p.prog.NumGroups+1))
	return out
}

// Index returns the start and end of the leftmost match at from or later, or nil.
func Index[T Unit](p *Program, s []T, from int) []int {
	out, _ := appendCaps(nil, p, s, from, slotsPerGroup)
	return out
}

func appendCaps[T Unit](dst []int, p *Program, s []T, from, n int) ([]int, bool) {
	m := p.acquire()
	defer p.pool.Put(m)
	if !Exec(p.prog, m, s, from) {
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

func (p *Program) acquire() *Machine {
	if m, ok := p.pool.Get().(*Machine); ok {
		return m
	}
	return NewMachine(p.prog)
}
