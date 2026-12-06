// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package ast

// Pattern is an expression bound to the parser of its dialect.
type Pattern struct {
	expr  string
	parse func(expr string) (*Regexp, error)
}

// NewPattern is here, not in the root package, so that only this module can make a Pattern
// while the tree is internal.
func NewPattern(expr string, parse func(expr string) (*Regexp, error)) Pattern {
	return Pattern{expr: expr, parse: parse}
}

func (p Pattern) String() string { return p.expr }

// Parse returns a nil tree and a nil error for the zero Pattern.
func (p Pattern) Parse() (*Regexp, error) {
	if p.parse == nil {
		return nil, nil //nolint:nilnil // the caller reports the zero Pattern in its own terms
	}
	return p.parse(p.expr)
}
