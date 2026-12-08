// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package parse

import "github.com/tom96da/re7/internal/ast"

func (p *parser) group(depth int) (*ast.Node, error) {
	var index int
	var extension Extension
	outer := p.options
	if p.eatByte(p.syntax.GroupExtension) {
		var err error
		if extension, index, err = p.extension(); err != nil {
			return nil, err
		}
	} else {
		p.groups++
		index = p.groups
	}
	body, err := p.alternation(depth + 1)
	if err != nil {
		return nil, err
	}
	if !p.eatByte(p.syntax.GroupClose) {
		return nil, p.Fail("missing '" + string(rune(p.syntax.GroupClose)) + "'")
	}
	p.options = outer
	switch {
	case extension.Lookahead:
		return &ast.Node{Kind: ast.KindLook, Subs: []*ast.Node{body}, Negate: extension.Negate}, nil
	case index == 0:
		// A node of its own, so that a quantifier can follow even when the body is an assertion.
		return &ast.Node{Kind: ast.KindConcat, Subs: []*ast.Node{body}}, nil
	}
	return &ast.Node{Kind: ast.KindGroup, Subs: []*ast.Node{body}, Index: index}, nil
}

// extension reads what opens an extended group, and returns the number of the group if it has one.
func (p *parser) extension() (Extension, int, error) {
	extension, width := p.syntax.Extension(p.src[p.pos:])
	p.pos += width
	switch {
	case extension.NonCapturing, extension.Lookahead:
		return extension, 0, nil
	case extension.Named:
		index, err := p.namedGroup()
		return extension, index, err
	case extension.Unsupported != "":
		return extension, 0, p.Unsupported(extension.Unsupported)
	}
	return extension, 0, p.modifiers()
}

// modifiers reads an inline modifier up to the colon and changes the options in effect.
func (p *parser) modifiers() error {
	added, err := p.modifierSet()
	if err != nil {
		return err
	}
	var removed Options
	if p.eatByte('-') {
		if removed, err = p.modifierSet(); err != nil {
			return err
		}
	}
	switch {
	case !p.eatByte(':'), added|removed == 0:
		return p.Fail("invalid group")
	case added&removed != 0:
		return p.Fail("flag both added and removed")
	}
	p.options = p.options&^removed | added
	return nil
}

func (p *parser) modifierSet() (Options, error) {
	var set Options
	for p.pos < len(p.src) {
		option, ok := p.syntax.Modifier(p.src[p.pos])
		if !ok {
			break
		}
		if set.has(option) {
			return 0, p.Fail("repeated flag")
		}
		set |= option
		p.pos++
	}
	return set, nil
}
