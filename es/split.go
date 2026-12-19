// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"math"

	"github.com/tom96da/re7/internal/engine"
	"github.com/tom96da/re7/internal/parse"
)

// items gives the items to a Splitter until there are as many as the limit.
type items struct {
	splitter *parse.Splitter
	room     int
}

// emit reports whether the limit is reached.
func (p *items) emit(start, end int) bool {
	p.splitter.Emit(start, end)
	p.room--
	return p.room == 0
}

func (p *items) groups(caps []int) bool {
	for group := 1; group < len(caps)/engine.SlotsPerGroup; group++ {
		if p.emit(caps[engine.SlotsPerGroup*group], caps[engine.SlotsPerGroup*group+1]) {
			return true
		}
	}
	return false
}

// Split is what Symbol.split does, with a negative limit for none. It leaves lastIndex as it was.
func (v View[E, S]) Split(text []S, limit int) [][]S {
	base := v.base
	base.Hooks = v.Hooks
	return base.Split(text, limit)
}

// splitText is Symbol.split of the specification, where a negative limit is none.
// A group that has no text is an item without text.
func splitText(s *parse.Splitter) {
	out := &items{splitter: s, room: s.Limit}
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
