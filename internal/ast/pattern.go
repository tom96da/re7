// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package ast

// Dialect reads the expressions of one syntax.
type Dialect interface {
	Parse(expr string) (*Tree, error)
}

// Pattern is an expression bound to its dialect.
type Pattern struct {
	expr    string
	dialect Dialect
}

// NewPattern is here, not in the root package, so that only this module can make a Pattern
// while the tree is internal.
func NewPattern(expr string, dialect Dialect) Pattern {
	return Pattern{expr: expr, dialect: dialect}
}

// DialectOf is a function, not a method, so that the root package's alias of Pattern does not publish it.
func DialectOf[T Dialect](p Pattern) (T, bool) {
	dialect, ok := p.dialect.(T)
	return dialect, ok
}

func (p Pattern) String() string { return p.expr }

// Parse returns a nil tree and a nil error for the zero Pattern.
func (p Pattern) Parse() (*Tree, error) {
	if p.dialect == nil {
		return nil, nil //nolint:nilnil // the caller reports the zero Pattern in its own terms
	}
	return p.dialect.Parse(p.expr) //nolint:wrapcheck // the dialect's error already names the pattern
}
