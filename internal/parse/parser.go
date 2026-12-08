// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package parse

import "github.com/tom96da/re7/internal/ast"

// maxDepth bounds group nesting so that a hostile pattern cannot exhaust the stack.
const maxDepth = 1000

type parser struct {
	Cursor

	syntax  *Syntax
	options Options // In effect at the cursor.
	groups  int
	names   *naming
	refs    []pending
	lent    *Cursor
}

// Parse returns a *SyntaxError for an expression that the dialect does not allow. The Pattern is not
// the zero one.
// Returns the tree by value to avoid an allocation.
func Parse(pattern Pattern) (ast.Tree, error) {
	syntax := &pattern.spec.Syntax
	cursor := Cursor{src: pattern.expr, codeUnits: pattern.spec.Rules.CodeUnits}
	p := &parser{Cursor: cursor, syntax: syntax, options: pattern.options}
	root, err := p.alternation(0)
	if err != nil {
		return ast.Tree{}, err
	}
	if p.pos < len(p.src) {
		return ast.Tree{}, p.Fail("unmatched '" + string(rune(syntax.GroupClose)) + "'")
	}
	if err := p.resolve(); err != nil {
		return ast.Tree{}, err
	}
	return ast.Tree{Root: root, NumGroups: p.groups, Names: p.byGroup()}, nil
}

// lend returns a copy of the cursor for a dialect to read with, to be copied back.
// Keeps the whole parser from moving to the heap, with one allocation for all that a dialect reads.
func (p *parser) lend() *Cursor {
	if p.lent == nil {
		p.lent = new(Cursor)
	}
	*p.lent = p.Cursor
	return p.lent
}

// next returns the token at the cursor, which is not at the end.
func (p *parser) next() token { return p.syntax.table[p.src[p.pos]] }

func (p *parser) eatByte(b byte) bool {
	if b == 0 || p.pos >= len(p.src) || p.src[p.pos] != b {
		return false
	}
	p.pos++
	return true
}

func (p *parser) alternation(depth int) (*ast.Node, error) {
	if depth > maxDepth {
		return nil, p.Fail("pattern is nested too deeply")
	}
	mark := p.names.mark()
	var alts []*ast.Node
	var aside []string
	for {
		n, err := p.concatenation(depth)
		if err != nil {
			return nil, err
		}
		alts = append(alts, n)
		if !p.eatByte(p.syntax.Alternate) {
			break
		}
		// The names of one alternative are free in the next.
		aside = p.names.leave(mark, aside)
	}
	if len(aside) > 0 {
		p.names.enter(aside...)
	}
	if len(alts) == 1 {
		return alts[0], nil
	}
	return &ast.Node{Kind: ast.KindAlt, Subs: alts}, nil
}

func (p *parser) concatenation(depth int) (*ast.Node, error) {
	var items []*ast.Node
	for p.pos < len(p.src) {
		if t := p.next(); t == tokenAlternate || t == tokenGroupClose {
			break
		}
		n, err := p.term(depth)
		if err != nil {
			return nil, err
		}
		items = append(items, n)
	}
	switch len(items) {
	case 0:
		return &ast.Node{Kind: ast.KindEmpty}, nil
	case 1:
		return items[0], nil
	}
	return &ast.Node{Kind: ast.KindConcat, Subs: items}, nil
}

func (p *parser) term(depth int) (*ast.Node, error) {
	atom, err := p.atom(depth)
	if err != nil {
		return nil, err
	}
	switch atom.Kind {
	case ast.KindRune, ast.KindClass, ast.KindAssert, ast.KindBackref:
		atom.Fold = p.options.has(FoldCase)
	case ast.KindEmpty, ast.KindAny, ast.KindConcat, ast.KindAlt, ast.KindRepeat, ast.KindGroup, ast.KindLook:
	}
	q, ok, err := p.quantifier()
	if err != nil || !ok {
		return atom, err
	}
	if atom.Kind == ast.KindAssert || atom.Kind == ast.KindLook && (atom.Behind || p.syntax.Strict) {
		return nil, p.Fail("nothing to repeat")
	}
	lazy := p.eatByte(p.syntax.Lazy)
	return &ast.Node{Kind: ast.KindRepeat, Subs: []*ast.Node{atom}, Lo: q.low, Hi: q.high, Lazy: lazy}, nil
}

func (p *parser) atom(depth int) (*ast.Node, error) {
	switch p.next() {
	case tokenGroupOpen:
		p.pos++
		return p.group(depth)
	case tokenBegin:
		p.pos++
		return p.assertion(ast.AssertBeginText, ast.AssertBeginLine), nil
	case tokenEnd:
		p.pos++
		return p.assertion(ast.AssertEndText, ast.AssertEndLine), nil
	case tokenAny:
		p.pos++
		return p.anyCharacter(), nil
	case tokenClass:
		p.pos++
		return p.class()
	case tokenEscape:
		p.pos++
		return p.escape()
	case tokenStar, tokenPlus, tokenQuest:
		return nil, p.Fail("nothing to repeat")
	case tokenRepeatOpen:
		if p.atBraces() {
			return nil, p.Fail("nothing to repeat")
		}
		if p.syntax.Strict {
			return nil, p.Fail("incomplete quantifier")
		}
	case tokenBare:
		return nil, p.Fail("lone closing bracket")
	case tokenLiteral, tokenGroupClose, tokenAlternate:
	}
	return &ast.Node{Kind: ast.KindRune, Rune: p.Rune()}, nil
}

func (p *parser) assertion(text, line ast.Assertion) *ast.Node {
	if p.options.has(Multiline) {
		return &ast.Node{Kind: ast.KindAssert, Assert: line}
	}
	return &ast.Node{Kind: ast.KindAssert, Assert: text}
}

func (p *parser) anyCharacter() *ast.Node {
	if p.options.has(DotAll) {
		return &ast.Node{Kind: ast.KindAny}
	}
	return &ast.Node{Kind: ast.KindClass, Ranges: p.syntax.LineTerminators, Negate: true}
}
