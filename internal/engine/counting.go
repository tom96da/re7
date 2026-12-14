// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

// counting holds what the counts and the counted loops of a search keep of its text.
type counting struct {
	runs []stretch // For each register of an OpCount, what it last read of the text, made once needed.
	// For each row of least counts and each position, one more than the least count that has failed there, or 0.
	least   []int32
	lowered []int32 // The entries of least that may be set, unless the list is full. The others are zero.
	rows    int     // The rows of bits that the table holds. The failures of the rows after them are in sparse.
	leasts  int     // The rows of least counts that least holds, likewise.
	sparse  sparse
	// How many failures in counted loops were recorded. Past one for each position, the loops that can do so find the
	// counts that can match at each position instead, which costs about as much as that many failures.
	recorded int
	sets     bool     // Recorded is past that.
	viable   []viable // For the counted loops that found them, the counts that can match at each position.
	// Where the OpLoopHead of the loop is whose iterations are being collected, with where they end, or 0.
	collecting int
	ends       []int
	seen       *seen
}

// forget clears what the last search knew of its text. The table of least counts is cleared when it is next made.
func (c *counting) forget() {
	clear(c.runs)
	c.recorded, c.sets = 0, false
	c.viable = c.viable[:0]
}

// wipe empties the table of least counts and gives it entries entries.
func (c *counting) wipe(entries int) {
	// Avoids clearing the whole table, as a search can empty it at each start after using little of it.
	if len(c.lowered) < len(c.least)/listedShare {
		for _, at := range c.lowered {
			c.least[at] = 0
		}
	} else {
		clear(c.least)
	}
	c.lowered = c.lowered[:0]
	c.least = resized(c.least, entries)
}

// lower records at entry at that a failure holds from count on.
func (c *counting) lower(at, count int) {
	least := &c.least[at]
	// A run at a smaller count can have failed there since the branch was entered.
	if *least != 0 && int(*least) <= count+1 {
		return
	}
	if *least == 0 && len(c.lowered) < len(c.least)/listedShare {
		c.lowered = append(c.lowered, int32(at)) //nolint:gosec // below maxMemoBits
	}
	*least = int32(count + 1) //nolint:gosec // counts are below the limit of the parser
}
