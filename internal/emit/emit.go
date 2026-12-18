// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

// Package emit calls the hooks that a caller gives a call, for the events of what the call does.
package emit

import "github.com/tom96da/re7/internal/engine"

type event uint8

const (
	onCheckpoint event = iota + 1
	onMatch
	onResult
)

type Listening = struct {
	event    event
	listener any
}

type Hook[S byte | uint16] Listening

func OnCheckpoint(listener func()) Listening { return Listening{onCheckpoint, listener} }

func OnMatch(listener func(m *Submatches)) Listening { return Listening{onMatch, listener} }

func OnResult[S byte | uint16](listener func(p Piece[S])) Hook[S] { return Hook[S]{onResult, listener} }

type Kind uint8

const (
	PieceText Kind = iota + 1
	PieceReplacement
	PieceFunction
	PieceMissing
)

type Piece[S byte | uint16] struct {
	Kind       Kind
	Start, End int
	Units      []S
}

type Submatches struct {
	caps  []int
	named []engine.NamedGroup
}

// Len counts the groups and the match, which is group 0.
func (m *Submatches) Len() int { return len(m.caps) / engine.SlotsPerGroup }

// Group gives -1 for both positions of a group that took no part.
func (m *Submatches) Group(n int) (int, int) {
	return m.caps[engine.SlotsPerGroup*n], m.caps[engine.SlotsPerGroup*n+1]
}

// Named calls yield for each name of a group, in the order of first appearance, with the first group of the name that
// took part, or -1 for both positions if none did.
func (m *Submatches) Named(yield func(name string, start, end int)) {
	for _, g := range m.named {
		start, end := g.Find(m.caps)
		yield(g.Name, start, end)
	}
}

// Listeners are the hooks of one call by event. A nil one is not listened to.
type Listeners[S byte | uint16] struct {
	Checkpoint func()
	Match      func(caps []int)
	Result     func(p Piece[S])
}

// Listen sorts hooks by event, and calls the listeners of one event in the order given.
func Listen[S byte | uint16](hooks []Hook[S], p *engine.Program) Listeners[S] {
	var listeners Listeners[S]
	for _, hook := range hooks {
		switch hook.event {
		case onCheckpoint:
			listener := hook.listener.(func()) //nolint:forcetypeassert // OnCheckpoint made it
			listeners.Checkpoint = chain(listeners.Checkpoint, listener)
		case onMatch:
			listener := hook.listener.(func(*Submatches)) //nolint:forcetypeassert // OnMatch made it
			m := &Submatches{named: engine.NamedGroups(p)}
			listeners.Match = chainWith(listeners.Match, func(caps []int) {
				m.caps = caps
				listener(m)
			})
		case onResult:
			listener := hook.listener.(func(Piece[S])) //nolint:forcetypeassert // OnResult made it
			listeners.Result = chainWith(listeners.Result, listener)
		}
	}
	return listeners
}

// chain calls first, if there is one, and then second.
func chain(first, second func()) func() {
	if first == nil {
		return second
	}
	return func() {
		first()
		second()
	}
}

func chainWith[T any](first, second func(T)) func(T) {
	if first == nil {
		return second
	}
	return func(x T) {
		first(x)
		second(x)
	}
}

// Observe returns a function that gives each match to the listener of matches and then to each.
func (l *Listeners[S]) Observe(each func(caps []int)) func(caps []int) {
	if l.Match == nil {
		return each
	}
	match := l.Match
	return func(caps []int) {
		match(caps)
		each(caps)
	}
}

// ObserveSearch returns a function that does search and gives each match it finds to the listener of matches.
func (l *Listeners[S]) ObserveSearch(search func(from int) []int) func(from int) []int {
	if l.Match == nil {
		return search
	}
	match := l.Match
	return func(from int) []int {
		caps := search(from)
		if caps != nil {
			match(caps)
		}
		return caps
	}
}

// Emitter gives the pieces of a result to a listener, joining the ranges of one source that touch.
type Emitter[S byte | uint16] struct {
	Result  func(p Piece[S])
	waiting Piece[S] // The range that is not given yet, if its Kind is set.
}

// Text adds the units of the text from the position start up to the position end.
func (e *Emitter[S]) Text(start, end int) { e.add(PieceText, start, end) }

// Replacement adds the units of the replacement from the position start up to the position end.
func (e *Emitter[S]) Replacement(start, end int) { e.add(PieceReplacement, start, end) }

func (e *Emitter[S]) add(kind Kind, start, end int) {
	if start >= end {
		return
	}
	if e.waiting.Kind == kind && e.waiting.End == start {
		e.waiting.End = end
		return
	}
	e.Flush()
	e.waiting = Piece[S]{Kind: kind, Start: start, End: end}
}

// Units adds units that a function made.
func (e *Emitter[S]) Units(units []S) {
	if len(units) == 0 {
		return
	}
	e.Flush()
	e.Result(Piece[S]{Kind: PieceFunction, Units: units})
}

// Flush gives the range that is waiting, which has to be done before anything else of the caller runs.
func (e *Emitter[S]) Flush() {
	if e.waiting.Kind != 0 {
		e.Result(e.waiting)
		e.waiting.Kind = 0
	}
}

// Item gives an item of a list, which is a range of the text, or has no value for a negative start.
func Item[S byte | uint16](result func(p Piece[S]), start, end int) {
	if start < 0 {
		result(Piece[S]{Kind: PieceMissing, Start: -1, End: -1})
		return
	}
	result(Piece[S]{Kind: PieceText, Start: start, End: end})
}
