// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package re7

import (
	"errors"

	"github.com/tom96da/re7/internal/parse"
)

var (
	// ErrUnsupported reports a pattern feature that the syntax defines but re7 does not implement yet.
	ErrUnsupported = parse.ErrUnsupported
	// ErrTooLarge reports a pattern that compiles to more instructions than re7 accepts, or whose groups or classes
	// nest deeper than it reads. Neither is a syntax error.
	ErrTooLarge = parse.ErrTooLarge
	// ErrDialect reports a pattern of a dialect where only the default syntax has a text form.
	ErrDialect = errors.New("re7: pattern of a dialect")
)

// SyntaxError describes an invalid pattern.
type SyntaxError = parse.SyntaxError
