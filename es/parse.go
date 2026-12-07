// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"unicode/utf16"
	"unicode/utf8"

	"github.com/tom96da/re7"
	"github.com/tom96da/re7/internal/ast"
)

// maxDepth bounds group nesting so that a hostile pattern cannot exhaust the stack.
const maxDepth = 1000

const afterComma = 2

const (
	decimalBase = 10
	hexBase     = 16
	hexLetters  = 10
	controlMod  = 32
	hexByteLen  = 2
	hexUnitLen  = 4
)

// maxCount caps a repetition count at parse time; the engine rejects what is too large to compile.
const maxCount = 1 << 30

type parser struct {
	src    string
	pos    int
	groups int
	flags  Flag // In effect at pos.
}

type quant struct {
	lo, hi int // Hi below zero means unbounded.
}

func (p *parser) fail(msg string) error {
	return &re7.SyntaxError{Pattern: p.src, Offset: p.pos, Msg: msg}
}

func (p *parser) unsupported(msg string) error {
	return &re7.SyntaxError{Pattern: p.src, Offset: p.pos, Msg: msg + " is not supported yet", Err: re7.ErrUnsupported}
}

func (p *parser) eat(c byte) bool {
	if p.pos < len(p.src) && p.src[p.pos] == c {
		p.pos++
		return true
	}
	return false
}

func (p *parser) alternation(depth int) (*ast.Node, error) {
	if depth > maxDepth {
		return nil, p.fail("pattern is nested too deeply")
	}
	var alts []*ast.Node
	for {
		n, err := p.concatenation(depth)
		if err != nil {
			return nil, err
		}
		alts = append(alts, n)
		if !p.eat('|') {
			break
		}
	}
	if len(alts) == 1 {
		return alts[0], nil
	}
	return &ast.Node{Kind: ast.KindAlt, Subs: alts}, nil
}

func (p *parser) concatenation(depth int) (*ast.Node, error) {
	var items []*ast.Node
	for p.pos < len(p.src) && p.src[p.pos] != '|' && p.src[p.pos] != ')' {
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
	if atom.Kind == ast.KindRune || atom.Kind == ast.KindClass {
		atom.Fold = p.flags.has(IgnoreCase)
	}
	q, ok, err := p.quantifier()
	if err != nil || !ok {
		return atom, err
	}
	if atom.Kind == ast.KindAssert {
		return nil, p.fail("nothing to repeat")
	}
	lazy := p.eat('?')
	return &ast.Node{Kind: ast.KindRepeat, Subs: []*ast.Node{atom}, Lo: q.lo, Hi: q.hi, Lazy: lazy}, nil
}

func (p *parser) atom(depth int) (*ast.Node, error) {
	switch p.src[p.pos] {
	case '^':
		p.pos++
		return p.assertion(ast.AssertBeginText, ast.AssertBeginLine), nil
	case '$':
		p.pos++
		return p.assertion(ast.AssertEndText, ast.AssertEndLine), nil
	case '.':
		p.pos++
		if p.flags.has(DotAll) {
			return &ast.Node{Kind: ast.KindAny}, nil
		}
		return &ast.Node{Kind: ast.KindClass, Ranges: lineTerminatorRanges(), Negate: true}, nil
	case '(':
		return p.group(depth)
	case '[':
		return p.class()
	case '\\':
		return p.escape()
	case '*', '+', '?':
		return nil, p.fail("nothing to repeat")
	case '{':
		if _, _, ok := parseBraces(p.src, p.pos); ok {
			return nil, p.fail("nothing to repeat")
		}
	}
	r, w := utf8.DecodeRuneInString(p.src[p.pos:])
	p.pos += w
	return &ast.Node{Kind: ast.KindRune, Rune: r}, nil
}

func (p *parser) assertion(text, line ast.Assertion) *ast.Node {
	if p.flags.has(Multiline) {
		return &ast.Node{Kind: ast.KindAssert, Assert: line, Ranges: lineTerminatorRanges()}
	}
	return &ast.Node{Kind: ast.KindAssert, Assert: text}
}

func (p *parser) quantifier() (quant, bool, error) {
	if p.pos >= len(p.src) {
		return quant{}, false, nil
	}
	switch p.src[p.pos] {
	case '*':
		p.pos++
		return quant{0, -1}, true, nil
	case '+':
		p.pos++
		return quant{1, -1}, true, nil
	case '?':
		p.pos++
		return quant{0, 1}, true, nil
	case '{':
		q, end, found := parseBraces(p.src, p.pos)
		if !found {
			return quant{}, false, nil
		}
		p.pos = end
		if q.hi >= 0 && q.lo > q.hi {
			return quant{}, false, p.fail("numbers out of order in {} quantifier")
		}
		return q, true, nil
	}
	return quant{}, false, nil
}

// parseBraces reads a brace quantifier at src[at] and returns the offset after it.
func parseBraces(src string, at int) (quant, int, bool) {
	low, i, ok := digits(src, at+1)
	if !ok || i >= len(src) {
		return quant{}, 0, false
	}
	switch src[i] {
	case '}':
		return quant{low, low}, i + 1, true
	case ',':
		if i+1 < len(src) && src[i+1] == '}' {
			return quant{low, -1}, i + afterComma, true
		}
		high, j, found := digits(src, i+1)
		if found && j < len(src) && src[j] == '}' {
			return quant{low, high}, j + 1, true
		}
	}
	return quant{}, 0, false
}

func digits(src string, i int) (int, int, bool) {
	n, ok := 0, false
	for ; i < len(src) && '0' <= src[i] && src[i] <= '9'; i++ {
		n = min(n*decimalBase+int(src[i]-'0'), maxCount)
		ok = true
	}
	return n, i, ok
}

func (p *parser) group(depth int) (*ast.Node, error) {
	p.pos++
	index := 0
	outer := p.flags
	if p.eat('?') {
		if err := p.groupPrefix(); err != nil {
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
	if !p.eat(')') {
		return nil, p.fail("missing ')'")
	}
	p.flags = outer
	if index == 0 {
		// A group of its own, so that a quantifier can follow even when the body is an assertion.
		return &ast.Node{Kind: ast.KindConcat, Subs: []*ast.Node{body}}, nil
	}
	return &ast.Node{Kind: ast.KindGroup, Subs: []*ast.Node{body}, Index: index}, nil
}

func (p *parser) groupPrefix() error {
	switch {
	case p.eat(':'):
		return nil
	case p.eat('='), p.eat('!'):
		return p.unsupported("lookahead")
	case p.eat('<'):
		if p.eat('=') || p.eat('!') {
			return p.unsupported("lookbehind")
		}
		return p.unsupported("named group")
	}
	return p.modifiers()
}

// modifiers reads what follows "(?" up to the colon and changes the flags in effect.
func (p *parser) modifiers() error {
	added, err := p.modifierSet()
	if err != nil {
		return err
	}
	var removed Flag
	if p.eat('-') {
		if removed, err = p.modifierSet(); err != nil {
			return err
		}
	}
	switch {
	case !p.eat(':'), added|removed == 0:
		return p.fail("invalid group")
	case added&removed != 0:
		return p.fail("flag both added and removed")
	}
	p.flags = p.flags&^removed | added
	return nil
}

func (p *parser) modifierSet() (Flag, error) {
	var set Flag
	for p.pos < len(p.src) {
		flag, ok := flagOf(rune(p.src[p.pos]))
		if !ok {
			break
		}
		if set.has(flag) {
			return 0, p.fail("repeated flag")
		}
		set |= flag
		p.pos++
	}
	return set, nil
}

func (p *parser) class() (*ast.Node, error) {
	p.pos++
	negate := p.eat('^')
	var ranges []ast.Range
	for !p.eat(']') {
		if p.pos >= len(p.src) {
			return nil, p.fail("missing ']'")
		}
		lo, err := p.classAtom()
		if err != nil {
			return nil, err
		}
		added, err := p.classRange(lo)
		if err != nil {
			return nil, err
		}
		ranges = append(ranges, added...)
	}
	return &ast.Node{Kind: ast.KindClass, Ranges: ranges, Negate: negate}, nil
}

type classItem struct {
	r     rune
	set   []ast.Range
	isSet bool
}

func (it classItem) ranges() []ast.Range {
	if it.isSet {
		return it.set
	}
	return []ast.Range{{Lo: it.r, Hi: it.r}}
}

func (p *parser) classRange(first classItem) ([]ast.Range, error) {
	if p.pos+1 >= len(p.src) || p.src[p.pos] != '-' || p.src[p.pos+1] == ']' {
		return first.ranges(), nil
	}
	p.pos++
	last, err := p.classAtom()
	if err != nil {
		return nil, err
	}
	if first.isSet || last.isSet {
		out := append(first.ranges(), ast.Range{Lo: '-', Hi: '-'})
		return append(out, last.ranges()...), nil
	}
	if first.r > last.r {
		return nil, p.fail("range out of order in character class")
	}
	return []ast.Range{{Lo: first.r, Hi: last.r}}, nil
}

func (p *parser) classAtom() (classItem, error) {
	if p.src[p.pos] != '\\' {
		r, w := utf8.DecodeRuneInString(p.src[p.pos:])
		p.pos += w
		return classItem{r: r}, nil
	}
	p.pos++
	if p.pos >= len(p.src) {
		return classItem{}, p.fail("\\ at end of pattern")
	}
	c := p.src[p.pos]
	if ranges, negate, ok := escapeSet(c); ok {
		p.pos++
		if negate {
			ranges = complement(ranges)
		}
		return classItem{set: ranges, isSet: true}, nil
	}
	if c == 'b' {
		p.pos++
		return classItem{r: '\b'}, nil
	}
	r, err := p.characterEscape()
	return classItem{r: r}, err
}

func (p *parser) escape() (*ast.Node, error) {
	p.pos++
	if p.pos >= len(p.src) {
		return nil, p.fail("\\ at end of pattern")
	}
	c := p.src[p.pos]
	if ranges, negate, ok := escapeSet(c); ok {
		p.pos++
		return &ast.Node{Kind: ast.KindClass, Ranges: ranges, Negate: negate}, nil
	}
	switch {
	case c == 'b':
		p.pos++
		return &ast.Node{Kind: ast.KindAssert, Assert: ast.AssertWordBoundary}, nil
	case c == 'B':
		p.pos++
		return &ast.Node{Kind: ast.KindAssert, Assert: ast.AssertNotWordBoundary}, nil
	case '1' <= c && c <= '9':
		return nil, p.unsupported("back reference")
	case c == 'k':
		return nil, p.unsupported("named back reference")
	}
	r, err := p.characterEscape()
	if err != nil {
		return nil, err
	}
	return &ast.Node{Kind: ast.KindRune, Rune: r}, nil
}

// characterEscape reads the escape at p.pos, which is just after the backslash.
func (p *parser) characterEscape() (rune, error) {
	r, w := utf8.DecodeRuneInString(p.src[p.pos:])
	p.pos += w
	if simple, ok := simpleEscape(r); ok {
		return simple, nil
	}
	switch r {
	case '0':
		if p.pos < len(p.src) && '0' <= p.src[p.pos] && p.src[p.pos] <= '9' {
			return 0, p.unsupported("legacy octal escape")
		}
		return 0, nil
	case 'c':
		return p.controlEscape(), nil
	case 'x':
		if value, ok := p.hex(hexByteLen); ok {
			return value, nil
		}
	case 'u':
		return p.unicodeEscape(), nil
	}
	return r, nil
}

func simpleEscape(r rune) (rune, bool) {
	switch r {
	case 't':
		return '\t', true
	case 'n':
		return '\n', true
	case 'v':
		return '\v', true
	case 'f':
		return '\f', true
	case 'r':
		return '\r', true
	}
	return 0, false
}

// controlEscape reads the letter of \cX, or rewinds so that the c is read again.
func (p *parser) controlEscape() rune {
	if p.pos < len(p.src) && isLetter(p.src[p.pos]) {
		p.pos++
		return rune(p.src[p.pos-1] % controlMod)
	}
	p.pos--
	return '\\'
}

func isLetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }

func (p *parser) unicodeEscape() rune {
	high, ok := p.hex(hexUnitLen)
	if !ok {
		return 'u'
	}
	if !utf16.IsSurrogate(high) || high >= 0xdc00 {
		return high
	}
	saved := p.pos
	if p.eat('\\') && p.eat('u') {
		if lo, found := p.hex(hexUnitLen); found && lo >= 0xdc00 && utf16.IsSurrogate(lo) {
			return utf16.DecodeRune(high, lo)
		}
	}
	p.pos = saved
	return high
}

// hex reads exactly n hex digits, or nothing.
func (p *parser) hex(n int) (rune, bool) {
	if p.pos+n > len(p.src) {
		return 0, false
	}
	var value rune
	for _, c := range []byte(p.src[p.pos : p.pos+n]) {
		digit := hexValue(c)
		if digit < 0 {
			return 0, false
		}
		value = value*hexBase + digit
	}
	p.pos += n
	return value, true
}

func hexValue(c byte) rune {
	switch {
	case '0' <= c && c <= '9':
		return rune(c - '0')
	case 'a' <= c && c <= 'f':
		return rune(c-'a') + hexLetters
	case 'A' <= c && c <= 'F':
		return rune(c-'A') + hexLetters
	}
	return -1
}
