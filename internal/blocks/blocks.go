// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

// Package blocks builds a result of unknown length without copying it again each time it grows.
package blocks

import "slices"

// A block holds unitsPerBlock units, or ItemsPerBlock items, before it is full. A run of the text with longRun units
// or more stays where it is, and a block of units has room for a run of less. The sizes avoid a list that is as long
// as the result, and a block that is much larger than a short result needs.
const (
	unitsPerBlock = 1 << 16
	ItemsPerBlock = 1 << 14
	slackShare    = 16
	longRun       = unitsPerBlock / slackShare
)

// Builder collects the units of a replacement, or the items of a list. The result is copied once, to a slice of its
// length, however many blocks it takes. A result that stays within one block is the block itself.
type Builder[T any] struct {
	done  [][]T // The blocks that are full, and the long runs of the text that stay where they are.
	block []T   // The block that is being filled.
	size  int   // The units or items in done.
	Limit int   // How many items a block holds before it is full, or unitsPerBlock if it is 0.
}

// blockSize is how many items a block holds before it is full.
func (b *Builder[T]) blockSize() int {
	if b.Limit == 0 {
		return unitsPerBlock
	}
	return b.Limit
}

// Add appends a run of the text, which stays where it is if it is long.
func (b *Builder[T]) Add(run []T) {
	if len(run) >= longRun {
		b.keep(run)
		return
	}
	if len(run) > 0 {
		b.Put(append(b.Dst(), run...))
	}
}

// keep puts the block that is being filled, and then the run, among the full ones. What is left of the block stays
// for what follows, which avoids a new block after each long run.
func (b *Builder[T]) keep(run []T) {
	if len(b.block) > 0 {
		b.done = append(b.done, slices.Clip(b.block))
		b.size += len(b.block)
		b.block = b.block[len(b.block):]
	}
	b.done = append(b.done, run)
	b.size += len(run)
}

// Dst returns the block to append to. From the second block on it is made with room for a short run, so that it does
// not grow when the run that ends it is added.
func (b *Builder[T]) Dst() []T {
	if b.block == nil && len(b.done) > 0 {
		room := b.blockSize()
		if b.Limit == 0 {
			room += room / slackShare
		}
		b.block = make([]T, 0, room)
	}
	return b.block
}

// Put takes back the block that something was appended to.
func (b *Builder[T]) Put(block []T) {
	b.block = block
	if len(block) >= b.blockSize() {
		b.done = append(b.done, block)
		b.size += len(block)
		b.block = nil
	}
}

// Result returns everything that was added, in a slice of its length unless it is the block that is being filled.
func (b *Builder[T]) Result() []T {
	if len(b.done) == 0 {
		return b.block
	}
	if len(b.done) == 1 && len(b.block) == 0 {
		return Clone(b.done[0])
	}
	// Avoids clearing what the copy overwrites.
	out := make([]T, 0, b.size+len(b.block))
	for _, part := range b.done {
		out = append(out, part...)
	}
	return append(out, b.block...)
}

// Clone copies s to a slice of its length, and is nil for an empty one as append is.
func Clone[T any](s []T) []T {
	if len(s) == 0 {
		return nil
	}
	// Avoids clearing what the copy overwrites.
	out := make([]T, len(s))
	copy(out, s)
	return out
}
