// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

// Package blocks builds a result of unknown length without copying it again each time it grows.
package blocks

import "slices"

// The sizes avoid one list as long as the result, and a block much larger than a short result needs.
const (
	unitsPerBlock = 1 << 16
	itemsPerBlock = 1 << 14
	firstItems    = 8
	directMax     = 1 << 20
)

const (
	slackDivisor = 16
	longRun      = unitsPerBlock / slackDivisor
	startSlack   = 8
	startDivisor = 4
	trimDivisor  = 32
)

// Builder collects the units of a replacement, or the items of a list. The result is copied once, to a slice of its
// length, however many blocks it takes. A result that stays within one block is the block itself.
type Builder[T any] struct {
	done    [][]T // The blocks that are full, and the long runs of the text that stay where they are.
	block   []T   // The block that is being filled.
	size    int   // The units or items in done.
	first   T     // The only item so far, held until a second one comes.
	held    bool  // Whether first is held, which avoids the first block for a list of one.
	flushed bool  // Whether a block has been full, after which the blocks have their size from the start.
	limit   int   // How many items a block holds before it is full, or unitsPerBlock if it is 0.
	start   int   // The capacity of the first block, or 0 for the growth of append.
	direct  bool  // Whether the long runs of the text are copied too, as the first block is as long as the text.
}

// NewItems returns a Builder for a list of items, as the lists of matches are.
func NewItems[T any]() Builder[T] { return Builder[T]{limit: itemsPerBlock, start: firstItems} }

// NewUnits returns a Builder for units, for a text of n units that is replaced in. The result is likely to be about as
// long as the text, so the first block is made to hold it, unless the text is so long that blocks are better.
func NewUnits[T any](n int) Builder[T] {
	switch {
	case n < longRun:
		return Builder[T]{start: n + n/startDivisor + startSlack}
	case n <= directMax:
		return Builder[T]{start: n, direct: true}
	}
	return Builder[T]{}
}

// blockSize is how many items a block holds before it is full.
func (b *Builder[T]) blockSize() int {
	if b.limit == 0 {
		return unitsPerBlock
	}
	return b.limit
}

// full is how many items the block being filled holds, or start for the first block if that is more.
func (b *Builder[T]) full() int {
	if !b.flushed && b.start > b.blockSize() {
		return b.start
	}
	return b.blockSize()
}

// Add appends a run of the text, which stays where it is if it is long.
func (b *Builder[T]) Add(run []T) {
	if len(run) >= longRun && !b.direct {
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

// Dst returns the block to append to. Once a block has been full the next one is made with its size and with room for
// a short run, so that it does not grow when the run that ends it is added.
func (b *Builder[T]) Dst() []T {
	if b.block != nil {
		return b.block
	}
	switch {
	case b.flushed:
		room := b.blockSize()
		if b.limit == 0 {
			room += room / slackDivisor
		}
		b.block = make([]T, 0, room)
	case b.start > 0:
		b.block = make([]T, 0, b.start)
	}
	return b.block
}

// Append adds one item.
func (b *Builder[T]) Append(item T) {
	// Avoids a call for an item that fits the block, which most do. A block that append made longer than a block holds is
	// full at that length.
	if n := len(b.block) + 1; n < cap(b.block) && n < b.limit {
		b.block = append(b.block, item)
		return
	}
	b.appendSlow(item)
}

// appendSlow adds an item that is among the first two, or that fills the block.
func (b *Builder[T]) appendSlow(item T) {
	switch {
	case b.held:
		var none T
		first := b.first
		b.first, b.held = none, false
		b.Put(append(b.Dst(), first, item))
	case b.block == nil && len(b.done) == 0 && b.start > 0:
		b.first, b.held = item, true
	default:
		b.Put(append(b.Dst(), item))
	}
}

// Put takes back the block that something was appended to.
func (b *Builder[T]) Put(block []T) {
	b.block = block
	if len(block) >= b.full() {
		b.done = append(b.done, block)
		b.size += len(block)
		b.block = nil
		b.flushed = true
	}
}

// Result returns everything that was added, in a slice of its length unless it is the block that is being filled.
func (b *Builder[T]) Result() []T {
	if b.held {
		return []T{b.first}
	}
	if len(b.done) == 0 {
		if len(b.block) == 0 {
			return nil
		}
		return b.block
	}
	if len(b.done) == 1 && len(b.block) == 0 {
		// A block that was full is the result, while a run of the text that stays where it is has to be copied.
		if b.flushed {
			return b.done[0]
		}
		return Clone(b.done[0])
	}
	// Avoids clearing what the copy overwrites.
	out := make([]T, 0, b.size+len(b.block))
	for _, part := range b.done {
		out = append(out, part...)
	}
	return append(out, b.block...)
}

// Trimmed is Result without the spare capacity of a result that is in one block, which is given up by a copy if it is
// more than a thirty-second.
func (b *Builder[T]) Trimmed() []T {
	out := b.Result()
	if cap(out) > len(out)+len(out)/trimDivisor {
		return Clone(out)
	}
	return out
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
