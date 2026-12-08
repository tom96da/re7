// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package parse

import "github.com/tom96da/re7/internal/ast"

// pending is a reference whose group may come later in the pattern.
type pending struct {
	node   *ast.Node
	name   string // "" for a reference by number.
	offset int
}

func (p *parser) reference(escape *Escape) (*ast.Node, error) {
	offset := p.pos - 1
	cursor := p.lend()
	reference, err := escape.ReadReference(cursor)
	p.Cursor = *cursor
	if err != nil {
		return nil, err
	}
	if reference.Number == 0 && reference.Name == "" {
		return &ast.Node{Kind: ast.KindRune, Rune: reference.Rune}, nil
	}
	n := &ast.Node{Kind: ast.KindBackref, Index: reference.Number}
	p.refs = append(p.refs, pending{node: n, name: reference.Name, offset: offset})
	return n, nil
}

// resolve gives each reference its group, now that all the groups are known.
func (p *parser) resolve() error {
	for _, ref := range p.refs {
		if ref.name == "" {
			if ref.node.Index > p.groups {
				p.pos = ref.offset
				return p.Fail("reference to a missing group")
			}
			continue
		}
		var use nameUse
		if p.names != nil {
			use = p.names.uses[ref.name]
		}
		if use.first == 0 {
			p.pos = ref.offset
			return p.Fail("reference to a missing group")
		}
		ref.node.Index, ref.node.Duplicated = use.first, use.duplicated
	}
	return nil
}
