// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package parse

import (
	"fmt"
	"unicode/utf8"

	"github.com/tom96da/re7/internal/ast"
)

// maxDepth bounds group nesting so that a hostile pattern cannot exhaust the stack.
const maxDepth = 1000

type parser struct {
	Cursor

	syntax   *Syntax
	options  Options // In effect at the cursor.
	groups   int
	names    *naming
	refs     []pending
	lent     *Cursor
	quoteEnd string // What ends the quotation being read, or "" outside one.
}

// Parse returns a *SyntaxError for an expression that the dialect does not allow. The Pattern is not
// the zero one.
// Returns the tree by value to avoid an allocation.
func Parse(pattern Pattern) (ast.Tree, error) {
	if check := pattern.spec.Check; check != nil {
		if err := check(pattern.settings); err != nil {
			return ast.Tree{}, err
		}
	}
	syntax := &pattern.spec.Syntax
	cursor := Cursor{src: pattern.expr, codeUnits: pattern.spec.Rules.CodeUnits}
	p := &parser{Cursor: cursor, syntax: syntax, options: pattern.options}
	if syntax.ValidUTF8 && !utf8.ValidString(pattern.expr) {
		return ast.Tree{}, p.Fail("invalid UTF-8")
	}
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
		return nil, fmt.Errorf("%w: pattern is nested too deeply at offset %d", ErrTooLarge, p.pos)
	}
	mark := p.names.mark()
	var alts []*ast.Node
	var aside []string
	hasEmpty := false
	for {
		n, err := p.concatenation(depth)
		if err != nil {
			return nil, err
		}
		// Avoids trying again at each position what an earlier empty alternative has tried.
		if !hasEmpty || n.Kind != ast.KindEmpty {
			alts = append(alts, n)
		}
		hasEmpty = hasEmpty || n.Kind == ast.KindEmpty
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
		if t := p.next(); p.quoteEnd == "" && (t == tokenAlternate || t == tokenGroupClose) {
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
	atom, err := p.quotedOrAtom(depth)
	// Only the last character of a quotation can be repeated.
	if err != nil || p.quoteEnd != "" {
		return atom, err
	}
	return p.repeated(atom)
}

func (p *parser) quotedOrAtom(depth int) (*ast.Node, error) {
	if p.quoteEnd != "" {
		return p.quoted(), nil
	}
	atom, err := p.atom(depth)
	if err != nil {
		return nil, err
	}
	switch atom.Kind {
	case ast.KindRune, ast.KindClass, ast.KindAssert, ast.KindBackref:
		atom.Fold = p.options.has(FoldCase)
	case ast.KindEmpty, ast.KindAny, ast.KindConcat, ast.KindAlt, ast.KindRepeat, ast.KindGroup, ast.KindLook:
	}
	return atom, nil
}

func (p *parser) repeated(atom *ast.Node) (*ast.Node, error) {
	times, ok, err := p.quantifier()
	if err != nil || !ok {
		return atom, err
	}
	switch {
	// An empty atom is what a modifier or an empty quotation leaves.
	case atom.Kind == ast.KindEmpty,
		atom.Kind == ast.KindAssert && !p.syntax.RepeatAssertions,
		atom.Kind == ast.KindLook && (atom.Behind || p.syntax.Strict):
		return nil, p.Fail("nothing to repeat")
	}
	lazy := p.eatByte(p.syntax.Lazy) != p.options.has(Ungreedy)
	n := &ast.Node{Kind: ast.KindRepeat, Subs: []*ast.Node{atom}, Lo: times.low, Hi: times.high, Lazy: lazy}
	if p.overCount(times, n) {
		return nil, p.Fail("invalid repeat count")
	}
	return n, nil
}

func (p *parser) overCount(times quantifier, n *ast.Node) bool {
	limit := p.syntax.MaxCount
	switch {
	case limit == 0 || !times.counted:
		return false
	case times.low > limit || times.high > limit:
		return true
	}
	return (times.low > 1 || times.high > 1) && !withinCount(n, limit)
}

// quoted ends the quotation after its last character.
func (p *parser) quoted() *ast.Node {
	n := &ast.Node{Kind: ast.KindRune, Rune: p.Rune(), Fold: p.options.has(FoldCase)}
	if p.Eat(p.quoteEnd) || p.pos >= len(p.src) {
		p.quoteEnd = ""
	}
	return n
}

// quote returns the node of an empty quotation, or of its first character.
func (p *parser) quote(end string) *ast.Node {
	if p.Eat(end) || p.pos >= len(p.src) {
		return &ast.Node{Kind: ast.KindEmpty}
	}
	p.quoteEnd = end
	return p.quoted()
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
		if p.syntax.ClassReader != nil {
			cursor := p.lend()
			node, err := p.syntax.ClassReader(cursor, p.options.has(FoldCase))
			p.Cursor = *cursor
			return node, err
		}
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
