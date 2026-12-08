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
		// A modifier without a body stays in effect to the end of the group around it.
		if extension.bare {
			return &ast.Node{Kind: ast.KindEmpty}, nil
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
	case extension.Look:
		look := &ast.Node{Kind: ast.KindLook, Subs: []*ast.Node{body}}
		look.Behind, look.Negate = extension.Behind, extension.Negate
		return look, nil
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
	case extension.NonCapturing, extension.Look:
		return extension, 0, nil
	case extension.Named:
		index, err := p.namedGroup()
		return extension, index, err
	}
	var err error
	extension.bare, err = p.modifiers()
	return extension, 0, err
}

// modifiers reads an inline modifier and changes the options in effect, and reports whether it ends
// the group without a body.
func (p *parser) modifiers() (bool, error) {
	added, err := p.modifierSet()
	if err != nil {
		return false, err
	}
	var removed Options
	negated := p.eatByte('-')
	if negated {
		if removed, err = p.modifierSet(); err != nil {
			return false, err
		}
	}
	free := p.syntax.FreeModifiers
	bare := free && p.eatByte(p.syntax.GroupClose)
	switch {
	case !bare && !p.eatByte(':'), !free && added|removed == 0, free && negated && removed == 0:
		return false, p.Fail("invalid group")
	case !free && added&removed != 0:
		return false, p.Fail("flag both added and removed")
	}
	p.options = (p.options | added) &^ removed
	return bare, nil
}

func (p *parser) modifierSet() (Options, error) {
	var set Options
	for p.pos < len(p.src) {
		option, ok := p.syntax.Modifier(p.src[p.pos])
		if !ok {
			break
		}
		if set.has(option) && !p.syntax.FreeModifiers {
			return 0, p.Fail("repeated flag")
		}
		set |= option
		p.pos++
	}
	return set, nil
}
