// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package ucd

import (
	"slices"
	"sync"
)

// lazyStrings is the strings of a property, made on first use so that a program that never reads them does not.
type lazyStrings struct {
	once sync.Once
	list []string
}

// split returns the strings whose code points packed lists, each ending with 0.
func (l *lazyStrings) split(packed []rune) []string {
	l.once.Do(func() {
		for start := 0; start < len(packed); {
			end := start + slices.Index(packed[start:], 0)
			l.list = append(l.list, string(packed[start:end]))
			start = end + 1
		}
	})
	return l.list
}

func (l *lazyStrings) join(parts func() [][]string) []string {
	l.once.Do(func() { l.list = slices.Concat(parts()...) })
	return l.list
}
