// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package parse

type nameUse struct {
	first      int // The least number of a group with the name.
	inScope    int // How many of those groups can match together with one read now.
	duplicated bool
}

// naming is what a pattern with named groups needs, which most patterns do not have.
type naming struct {
	byNumber []string
	// The names of the groups that can match together with one read now.
	inScope []string
	uses    map[string]nameUse
}

func (p *parser) namedGroup() (int, error) {
	cursor := p.lend()
	name, err := p.syntax.GroupName(cursor)
	p.Cursor = *cursor
	if err != nil {
		return 0, err
	}
	if p.names == nil {
		p.names = &naming{uses: map[string]nameUse{}}
	}
	if p.syntax.UniqueNames && p.names.uses[name].inScope > 0 {
		return 0, p.Fail("duplicate group name")
	}
	p.groups++
	use := p.names.uses[name]
	if use.first == 0 {
		use.first = p.groups
	} else {
		use.duplicated = true
	}
	p.names.uses[name] = use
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
		use := n.uses[name]
		use.inScope++
		n.uses[name] = use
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
		use := n.uses[name]
		use.inScope--
		n.uses[name] = use
	}
	aside = append(aside, n.inScope[mark:]...)
	n.inScope = n.inScope[:mark]
	return aside
}
