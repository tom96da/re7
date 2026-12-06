// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package re7

import (
	"errors"
	"fmt"
)

var (
	// ErrUnsupported reports a pattern feature that the syntax defines but re7 does not implement yet.
	ErrUnsupported = errors.New("re7: unsupported feature")
	// ErrTooLarge reports a pattern that compiles to more instructions than re7 accepts.
	ErrTooLarge = errors.New("re7: expression too large")
)

// SyntaxError describes an invalid pattern.
type SyntaxError struct {
	Pattern string
	Offset  int // Byte offset in Pattern.
	Msg     string
	Err     error // The cause; may be nil.
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf("re7: invalid pattern %q at offset %d: %s", e.Pattern, e.Offset, e.Msg)
}

func (e *SyntaxError) Unwrap() error { return e.Err }
