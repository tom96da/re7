// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

// All calls yield with the caps of each successive match in s, at most limit of them unless limit is
// negative. The slice is only valid during the call.
func All[T Unit](p *Program, s []T, limit int, yield func(caps []int)) {
	m := p.acquire()
	defer p.pool.Put(m)
	// Latin-1 has no character that is two code units.
	if p.prog.codeUnits && !isLatin1[T]() {
		successive[codeUnits](p.prog, m, s, limit, yield)
		return
	}
	successive[codePoints](p.prog, m, s, limit, yield)
}

func successive[M mode, T Unit](p *Prog, m *Machine, s []T, limit int, yield func(caps []int)) {
	for pos, previousEnd := 0, unset; limit != 0 && search[M](p, m, s, pos); {
		start, end := m.caps[0], m.caps[1]
		pos = end
		counts := true
		if start == end {
			counts = p.emptyAfterMatch || start != previousEnd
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
