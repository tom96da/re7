// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package parse

import (
	"slices"

	"github.com/tom96da/re7/internal/ast"
)

const (
	decimalBase = 10
	// The count as written could overflow while it is read.
	maxCount = 1 << 30
)

type quantifier struct {
	low, high int // A high below zero means unbounded.
	counted   bool
}

// atBraces reports whether a counted repetition is next, without reading it.
func (p *parser) atBraces() bool {
	saved := p.pos
	_, found := p.braces()
	p.pos = saved
	return found
}

func (p *parser) quantifier() (quantifier, bool, error) {
	if p.pos >= len(p.src) {
		return quantifier{}, false, nil
	}
	switch p.next() {
	case tokenStar:
		p.pos++
		return quantifier{low: 0, high: -1}, true, nil
	case tokenPlus:
		p.pos++
		return quantifier{low: 1, high: -1}, true, nil
	case tokenQuest:
		p.pos++
		return quantifier{low: 0, high: 1}, true, nil
	case tokenRepeatOpen:
		return p.counted()
	case tokenLiteral, tokenGroupOpen, tokenGroupClose, tokenAlternate, tokenBegin, tokenEnd, tokenAny,
		tokenClass, tokenEscape, tokenBare:
	}
	return quantifier{}, false, nil
}

func (p *parser) counted() (quantifier, bool, error) {
	q, found := p.braces()
	if found && q.high >= 0 && q.low > q.high {
		braces := string([]byte{p.syntax.RepeatOpen, p.syntax.RepeatClose})
		return quantifier{}, false, p.Fail("numbers out of order in " + braces + " quantifier")
	}
	return q, found, nil
}

// braces reads a counted repetition. What is not well formed is left to be read as characters.
func (p *parser) braces() (quantifier, bool) {
	saved := p.pos
	if q, ok := p.counts(); ok {
		return q, true
	}
	p.pos = saved
	return quantifier{}, false
}

func (p *parser) counts() (quantifier, bool) {
	if !p.eatByte(p.syntax.RepeatOpen) {
		return quantifier{}, false
	}
	low, ok := p.number()
	if !ok {
		return quantifier{}, false
	}
	if p.eatByte(p.syntax.RepeatClose) {
		return quantifier{low, low, true}, true
	}
	if !p.eatByte(',') {
		return quantifier{}, false
	}
	if p.eatByte(p.syntax.RepeatClose) {
		return quantifier{low, -1, true}, true
	}
	high, ok := p.number()
	return quantifier{low, high, true}, ok && p.eatByte(p.syntax.RepeatClose)
}

func (p *parser) number() (int, bool) {
	if p.syntax.PlainCounts && p.pos+1 < len(p.src) && p.src[p.pos] == '0' && isDigit(p.src[p.pos+1]) {
		return 0, false
	}
	n, ok := 0, false
	for ; p.pos < len(p.src) && isDigit(p.src[p.pos]); p.pos++ {
		n = min(n*decimalBase+int(p.src[p.pos]-'0'), maxCount)
		ok = true
	}
	return n, ok
}

func isDigit(b byte) bool { return '0' <= b && b <= '9' }

// withinCount reports whether the counts nested in n multiply to no more than limit.
func withinCount(n *ast.Node, limit int) bool {
	if n.Kind == ast.KindRepeat {
		// An unbounded repetition counts as often as it must be done.
		count := n.Hi
		if count < 0 {
			count = n.Lo
		}
		switch {
		case n.Hi == 0:
			return true
		case count > limit:
			return false
		}
		limit /= max(count, 1)
	}
	return !slices.ContainsFunc(n.Subs, func(sub *ast.Node) bool { return !withinCount(sub, limit) })
}
