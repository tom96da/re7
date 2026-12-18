// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

// held returns what the group of a back reference holds, which is empty if the group holds nothing.
func (p *Code) held(inst *Inst, caps []int) (int, int) {
	group := inst.Arg
	if inst.Arg2 != 0 {
		group = p.participant(group, caps)
	}
	from, end := caps[SlotsPerGroup*group], caps[SlotsPerGroup*group+1]
	if from == unset || end == unset {
		return 0, 0
	}
	return from, end
}

func (p *Code) same(inst *Inst, a, b rune) bool {
	return a == b || inst.Op == OpBackrefFold && p.sameFolded(a, b)
}

// matchAgain reads at pos what the group of a back reference holds, and returns where that ends.
func matchAgain[M mode, T Unit](p *Code, inst *Inst, caps []int, s []T, pos int) (int, bool) {
	from, end := p.held(inst, caps)
	// Equal units are not enough, as a character of the text can start with the units of the group.
	for from < end {
		want, wantWidth := next[M](s, from)
		got, width := next[M](s, pos)
		if width == 0 || !p.same(inst, want, got) {
			return pos, false
		}
		from += wantWidth
		pos += width
	}
	return pos, true
}

// matchAgainBehind compares from the end of the group with what ends at pos, and returns where that starts.
func matchAgainBehind[M mode, T Unit](p *Code, inst *Inst, caps []int, s []T, pos int) (int, bool) {
	from, end := p.held(inst, caps)
	for from < end {
		if pos == 0 {
			return pos, false
		}
		want, wantWidth := prev[M](s, end)
		got, width := prev[M](s, pos)
		if !p.same(inst, want, got) {
			return pos, false
		}
		end -= wantWidth
		pos -= width
	}
	return pos, true
}

// participant returns the group that holds something among those with the name of group first.
func (p *Code) participant(first int, caps []int) int {
	names := p.Names.ByNumber
	for group := first; group < len(names); group++ {
		if names[group] == names[first] && caps[SlotsPerGroup*group] != unset && caps[SlotsPerGroup*group+1] != unset {
			return group
		}
	}
	return first
}

func (p *Code) sameFolded(a, b rune) bool {
	if p.Canonicalize == nil {
		return foldEqual(a, b)
	}
	return p.Canonicalize(a) == p.Canonicalize(b)
}
