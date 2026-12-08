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

type namedGroups struct {
	first      int
	duplicated bool
}

func (p *parser) reference(escape *Escape) (*ast.Node, error) {
	offset := p.pos - 1
	// Keeps the whole parser from moving to the heap.
	cursor := p.Cursor
	reference, err := escape.ReadReference(&cursor)
	p.Cursor = cursor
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
func (p *parser) resolve(names []string) error {
	var named map[string]namedGroups
	for _, ref := range p.refs {
		if ref.name == "" {
			if ref.node.Index > p.groups {
				p.pos = ref.offset
				return p.Fail("reference to a missing group")
			}
			continue
		}
		// Avoids searching the names once for each reference.
		if named == nil {
			named = byName(names)
		}
		groups, ok := named[ref.name]
		if !ok {
			p.pos = ref.offset
			return p.Fail("reference to a missing group")
		}
		ref.node.Index, ref.node.Duplicated = groups.first, groups.duplicated
	}
	return nil
}

func byName(names []string) map[string]namedGroups {
	named := map[string]namedGroups{}
	for number, name := range names {
		if name == "" {
			continue
		}
		groups, seen := named[name]
		if !seen {
			groups.first = number
		}
		groups.duplicated = seen
		named[name] = groups
	}
	return named
}
