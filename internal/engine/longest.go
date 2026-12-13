// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

// The longest match starts where the first match does. A run from there goes every way to find the farthest end,
// and another run takes the groups of the first way to that end. A run that backtracks long remembers failures, so
// that it takes time in proportion to the text.

func searchLongest[M mode, T Unit](p *Code, m *Machine, s []T, from int) bool {
	m.longest = false
	found := search[M](p, m, s, from)
	m.longest = true
	if !found {
		return false
	}
	start := m.caps[0]
	remembering, budget := m.memo.on, m.budget
	m.target, m.farthest = widest, m.caps[1]
	runFresh[M](p, m, s, start)
	// Of the ways to the farthest end, the first gives the groups that Go's regexp gives.
	m.target = m.farthest
	found = runFresh[M](p, m, s, start)
	m.target = anyEnd
	// Avoids leaving the next search a table of failures toward a target, which would make it skip ways that can match.
	m.memo.ready = false
	if remembering {
		m.remember(p, len(s))
	}
	m.memo.on, m.budget = remembering, budget
	return found
}

// runFresh runs at start with what is left of the allowance of backtracks, and then on a table of its own, as the
// failures that a table holds depend on the target.
func runFresh[M mode, T Unit](p *Code, m *Machine, s []T, start int) bool {
	m.reset()
	// Avoids an allowance for each run, which the runs at all the starts would use up again and again.
	if m.allowance > 0 {
		m.budget = m.allowance
		matched := execute[M, counted](m, p, s, start)
		m.allowance = max(m.budget, 0)
		if matched || !m.retry {
			return matched
		}
		m.retry = false
		m.reset()
	}
	m.memo.ready = false
	if m.remember(p, len(s)) {
		p = p.remembering()
	}
	return execute[M, uncounted](m, p, s, start)
}
