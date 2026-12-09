// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package standard

import "github.com/tom96da/re7/internal/parse"

// split is what Go's regexp does.
func split(s *parse.Splitter) {
	if !s.EmptyPattern && s.Length == 0 {
		s.Emit(0, 0)
		return
	}
	beg, end, count := 0, 0, 0
	s.Separators(func(start, stop int) bool {
		if s.Limit > 0 && count >= s.Limit-1 {
			return false
		}
		end = start
		if stop != 0 {
			s.Emit(beg, end)
			count++
		}
		beg = stop
		return true
	})
	if end != s.Length {
		s.Emit(beg, s.Length)
	}
}
