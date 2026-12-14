// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package parse

import (
	"cmp"
	"slices"
	"strings"

	"github.com/tom96da/re7/internal/ast"
)

const (
	decimalBase = 10
	// The count as written could overflow while it is read.
	maxCount = 1 << 30
)

type quantifier struct {
	low, high  int // A high below zero means unbounded.
	counted    bool
	outOfOrder bool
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
	if found && q.outOfOrder {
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
	start := p.pos
	low, ok := p.number()
	least := p.src[start:p.pos]
	if !ok {
		return quantifier{}, false
	}
	if p.eatByte(p.syntax.RepeatClose) {
		return quantifier{low: low, high: low, counted: true}, true
	}
	if !p.eatByte(',') {
		return quantifier{}, false
	}
	if p.eatByte(p.syntax.RepeatClose) {
		return quantifier{low: low, high: -1, counted: true}, true
	}
	start = p.pos
	high, ok := p.number()
	// Avoids comparing the counts as they were read, which are cut short and so can hide which one is larger.
	outOfOrder := largerDecimal(least, p.src[start:p.pos])
	return quantifier{low: low, high: high, counted: true, outOfOrder: outOfOrder}, ok && p.eatByte(p.syntax.RepeatClose)
}

func largerDecimal(one, other string) bool {
	one, other = strings.TrimLeft(one, "0"), strings.TrimLeft(other, "0")
	return cmp.Or(cmp.Compare(len(one), len(other)), strings.Compare(one, other)) > 0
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
