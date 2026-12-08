// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import "github.com/tom96da/re7/internal/ast"

func (c *compiler) backref(n *ast.Node) {
	in := Inst{Op: OpBackref, Arg: n.Index}
	if n.Fold {
		in.Op = OpBackrefFold
	}
	if n.Duplicated {
		in.Arg2 = 1
	}
	c.emit(in)
}

// matchAgain reads at pos what the group of a back reference holds, and returns where that ends.
// A group that holds nothing matches the empty string.
func matchAgain[M mode, T Unit](p *Prog, inst *Inst, caps []int, s []T, pos int) (int, bool) {
	group := inst.Arg
	if inst.Arg2 != 0 {
		group = p.participant(group, caps)
	}
	from, end := caps[slotsPerGroup*group], caps[slotsPerGroup*group+1]
	if from == unset || end == unset {
		return pos, true
	}
	// Equal units are not enough, as a character of the text can start with the units of the group.
	for from < end {
		want, wantWidth := next[M](s, from)
		got, width := next[M](s, pos)
		if width == 0 || want != got && (inst.Op != OpBackrefFold || !p.sameFolded(want, got)) {
			return pos, false
		}
		from += wantWidth
		pos += width
	}
	return pos, true
}

// participant returns the group that holds something among those with the name of group first.
func (p *Prog) participant(first int, caps []int) int {
	names := *p.names
	for group := first; group < len(names); group++ {
		if names[group] == names[first] && caps[slotsPerGroup*group+1] != unset {
			return group
		}
	}
	return first
}

func (p *Prog) sameFolded(a, b rune) bool {
	if p.canonicalize == nil {
		return foldEqual(a, b)
	}
	return p.canonicalize(a) == p.canonicalize(b)
}
