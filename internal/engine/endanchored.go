// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

import "slices"

// searchEndAnchored looks for a match that ends at the end of the text, by reading back from there.
func searchEndAnchored[M mode, T Unit](p *Code, m *Machine, s []T, from int) bool {
	start := from
	switch {
	case p.EndsWithLiteral:
		// Avoids looking through the text for the literal that every match ends with, which its last units tell.
		at := literalAtEnd(p, s, from)
		if at < 0 {
			return false
		}
		// Avoids the DFAs where the literal at the end is the only match that there can be.
		if p.EndLiteralOnly {
			return run[M](m, p, s, at)
		}
		if p.Prefix != "" {
			// Avoids reading back further than the first place that a match can start at.
			start, _ = skipTo(m, p, s, from)
		}
	case p.Prefix != "":
		// Avoids reading back through a text that lacks what every match starts with, which a literal tells at a speed
		// that the DFAs do not reach.
		if start, _ = skipTo(m, p, s, from); start < 0 {
			return false
		}
	// Avoids reading back through a text that lacks what every match contains, for the same reason.
	case p.Required != "" && !has(m, p, s, from):
		return false
	}
	// Avoids reading the text from the start, as a match ends at its end and the DFAs can read back from there.
	if found, ok := searchDFA[M](p, m, s, start); ok {
		return found
	}
	return searchScan[M](p, m, s, from)
}

// literalAtEnd returns where the prefix or, where there is none, the required text starts if s ends with it at from or
// later, or -1.
func literalAtEnd[T Unit](p *Code, s []T, from int) int {
	literal := p.Prefix
	if literal == "" {
		literal = p.Required
	}
	tail := literal
	switch {
	case isUTF8[T]():
	case isLatin1[T]():
		forms := encode(literal, &p.encoded)
		if !forms.narrowOK {
			return -1
		}
		tail = forms.narrow
	default:
		wide := encode(literal, &p.encoded).wide
		if at := len(s) - len(wide); at >= from && slices.Equal(utf16Units(s[at:]), wide) {
			return at
		}
		return -1
	}
	if at := len(s) - len(tail); at >= from && text(s[at:]) == tail {
		return at
	}
	return -1
}
