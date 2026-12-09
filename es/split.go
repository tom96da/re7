// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"math"

	"github.com/tom96da/re7/internal/parse"
)

const positionsPerGroup = 2

// parts gives the parts to a Splitter until there are as many as the limit.
type parts struct {
	splitter *parse.Splitter
	room     int
}

// emit reports whether the limit is reached.
func (p *parts) emit(from, to int) bool {
	p.splitter.Emit(from, to)
	p.room--
	return p.room == 0
}

func (p *parts) groups(caps []int) bool {
	for group := 1; group < len(caps)/positionsPerGroup; group++ {
		if p.emit(caps[positionsPerGroup*group], caps[positionsPerGroup*group+1]) {
			return true
		}
	}
	return false
}

// split is what the specification says of RegExp.prototype[Symbol.split], where a negative limit is none.
// A group that has no text is a part without text.
func split(s *parse.Splitter) {
	out := &parts{splitter: s, room: s.Limit}
	if s.Limit < 0 {
		out.room = math.MaxInt
	}
	if s.Length == 0 {
		if s.Search(0) == nil {
			out.emit(0, 0)
		}
		return
	}
	last := 0
	for pos := 0; pos < s.Length; {
		caps := s.Search(pos)
		if len(caps) == 0 || caps[0] >= s.Length {
			break
		}
		start, end := caps[0], min(caps[1], s.Length)
		if end == last {
			pos = s.Step(start)
			continue
		}
		if out.emit(last, start) || out.groups(caps) {
			return
		}
		last = end
		pos = last
	}
	out.emit(last, s.Length)
}
