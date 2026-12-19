// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package engine

// searchEndAnchored looks for a match that ends at the end of the text, by reading back from there.
func searchEndAnchored[M mode, T Unit](p *Code, m *Machine, s []T, from int) bool {
	start := from
	// Avoids reading back through a text that lacks what every match starts with or contains, which a literal tells at
	// a speed that the DFAs do not reach.
	if p.Prefix != "" {
		if start, _ = skipTo(m, p, s, from); start < 0 {
			return false
		}
	} else if p.Required != "" && !has(m, p, s, from) {
		return false
	}
	// Avoids reading the text from the start, as a match ends at its end and the DFAs can read back from there.
	if found, ok := searchDFA[M](p, m, s, start); ok {
		return found
	}
	return searchScan[M](p, m, s, from)
}
