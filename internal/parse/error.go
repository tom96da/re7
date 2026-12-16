// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

// Package parse reads a pattern as the definition of a dialect says to.
package parse

import (
	"errors"
	"fmt"
)

var (
	ErrUnsupported = errors.New("re7: unsupported feature")
	ErrTooLarge    = errors.New("re7: expression too large")
)

type SyntaxError struct {
	Pattern string
	Offset  int // Byte offset in Pattern.
	Msg     string
	Err     error // The cause, which may be nil.
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf("re7: invalid pattern %q at offset %d: %s", e.Pattern, e.Offset, e.Msg)
}

func (e *SyntaxError) Unwrap() error { return e.Err }
