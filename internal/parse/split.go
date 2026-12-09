// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package parse

// Splitter is what a dialect splits a text with. Positions are in units of the text.
type Splitter struct {
	Length int
	// Limit is the count that the caller gave. A negative one is no limit.
	Limit        int
	EmptyPattern bool

	search func(from int) []int
	step   func(pos int) int
	emit   func(from, to int)
}

func NewSplitter(length, limit int, emptyPattern bool, search func(from int) []int, step func(pos int) int,
	emit func(from, to int),
) *Splitter {
	return &Splitter{Length: length, Limit: limit, EmptyPattern: emptyPattern, search: search, step: step, emit: emit}
}

// Search returns the positions of the match and groups for the leftmost match that starts at from or later, or
// nil. The slice is only valid until the next search.
func (s *Splitter) Search(from int) []int { return s.search(from) }

// Step returns the position after the character at pos.
func (s *Splitter) Step(pos int) int { return s.step(pos) }

// Emit adds the part of the text between the positions from and to. A negative from is a part that has no text.
func (s *Splitter) Emit(from, to int) { s.emit(from, to) }

// Separators calls yield with the start and the end of each successive match, up to Limit of them unless
// it is negative, or until yield says to stop. An empty match right after another match is not one.
func (s *Splitter) Separators(yield func(start, stop int) bool) {
	pos, previousEnd := 0, -1
	for accepted := 0; s.Limit < 0 || accepted < s.Limit; {
		caps := s.Search(pos)
		if len(caps) == 0 {
			return
		}
		start, stop := caps[0], caps[1]
		pos = stop
		if start == stop {
			pos = s.Step(stop)
		}
		skipped := start == previousEnd && stop == previousEnd
		previousEnd = stop
		if skipped {
			continue
		}
		accepted++
		if !yield(start, stop) {
			return
		}
	}
}
