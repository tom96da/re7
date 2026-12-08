// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package parse

const (
	decimalBase = 10
	// Not the count as written, which could overflow while it is read.
	maxCount = 1 << 30
)

type quantifier struct {
	low, high int // A high below zero means unbounded.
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
		return quantifier{0, -1}, true, nil
	case tokenPlus:
		p.pos++
		return quantifier{1, -1}, true, nil
	case tokenQuest:
		p.pos++
		return quantifier{0, 1}, true, nil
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
		return quantifier{low, low}, true
	}
	if !p.eatByte(',') {
		return quantifier{}, false
	}
	if p.eatByte(p.syntax.RepeatClose) {
		return quantifier{low, -1}, true
	}
	high, ok := p.number()
	return quantifier{low, high}, ok && p.eatByte(p.syntax.RepeatClose)
}

func (p *parser) number() (int, bool) {
	n, ok := 0, false
	for ; p.pos < len(p.src) && '0' <= p.src[p.pos] && p.src[p.pos] <= '9'; p.pos++ {
		n = min(n*decimalBase+int(p.src[p.pos]-'0'), maxCount)
		ok = true
	}
	return n, ok
}
