// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package parse

// naming is what a pattern with named groups needs, which most patterns do not have.
type naming struct {
	byNumber []string
	// The names of the groups that can match together with one read now, and a count of each.
	inScope []string
	uses    map[string]int
}

func (p *parser) namedGroup() (int, error) {
	// Keeps the whole parser from moving to the heap.
	cursor := p.Cursor
	name, err := p.syntax.GroupName(&cursor)
	p.Cursor = cursor
	if err != nil {
		return 0, err
	}
	if p.names == nil {
		p.names = &naming{uses: map[string]int{}}
	}
	if p.syntax.UniqueNames && p.names.uses[name] > 0 {
		return 0, p.Fail("duplicate group name")
	}
	p.groups++
	for len(p.names.byNumber) < p.groups {
		p.names.byNumber = append(p.names.byNumber, "")
	}
	p.names.byNumber = append(p.names.byNumber, name)
	p.names.enter(name)
	return p.groups, nil
}

// byGroup returns the names by group number, or nil if no group is named.
func (p *parser) byGroup() []string {
	if p.names == nil {
		return nil
	}
	for len(p.names.byNumber) <= p.groups {
		p.names.byNumber = append(p.names.byNumber, "")
	}
	return p.names.byNumber
}

func (n *naming) enter(names ...string) {
	for _, name := range names {
		n.inScope = append(n.inScope, name)
		n.uses[name]++
	}
}

func (n *naming) mark() int {
	if n == nil {
		return 0
	}
	return len(n.inScope)
}

// leave takes the names after mark out of scope and returns aside with them added.
func (n *naming) leave(mark int, aside []string) []string {
	if n == nil {
		return aside
	}
	for _, name := range n.inScope[mark:] {
		n.uses[name]--
	}
	aside = append(aside, n.inScope[mark:]...)
	n.inScope = n.inScope[:mark]
	return aside
}
