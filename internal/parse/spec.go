// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package parse

import "github.com/tom96da/re7/internal/ast"

// Options change how a part of a pattern is read, and a group can change them for what it holds.
type Options uint8

const (
	FoldCase Options = 1 << iota
	Multiline
	DotAll
	Ungreedy // A repetition is lazy unless the lazy token follows it.
)

func (o Options) has(option Options) bool { return o&option != 0 }

// Syntax is how a dialect writes patterns. A zero token means the dialect has no such thing.
type Syntax struct {
	// The table of tokens cannot look up strings.
	GroupOpen, GroupClose   byte
	Alternate               byte
	Star, Plus, Quest, Lazy byte
	RepeatOpen, RepeatClose byte
	GroupExtension          byte // Follows GroupOpen to start an extension.

	// Brackets and braces do not stand for themselves, a class escape ends no range, and a lookahead is not
	// repeated. A lookbehind never is.
	Strict bool

	RepeatAssertions bool // An assertion takes a quantifier.
	PlainCounts      bool // A count that starts with a needless 0 leaves the braces as characters.
	MaxCount         int  // Bounds a count, and the product of nested counts. Zero means no bound.
	ValidUTF8        bool // The pattern must be valid UTF-8.
	// An inline modifier may also end at once without a body, repeat a letter, or be empty.
	FreeModifiers bool

	LeadingBracket bool // A ] that opens a class is a character.
	// ClassReader reads a class from after its opening bracket to its closing one, in place of the usual way.
	// Its second argument is whether case is ignored.
	ClassReader func(c *Cursor, fold bool) (*ast.Node, error)
	// Only a character starts a range, and only a character may end one.
	CharacterRanges bool
	// NamedClass is what [:name:] stands for in a class, where the name may start with ^.
	NamedClass func(name string) (Escape, bool)

	// Escape tells what the byte after a backslash stands for. A byte it does not know stands for
	// the character it starts. NewSpec asks about every byte once, so the answers must not vary.
	Escape func(c byte, inClass bool) (Escape, bool)
	// Extension matches what follows GroupExtension at the start of rest and returns its length.
	Extension func(rest string) (Extension, int)
	// GroupName reads the name of a group and what ends it, from after what opens it.
	GroupName   func(c *Cursor) (string, error)
	UniqueNames bool // A name is used again only in another alternative.
	// Modifier is the option that a letter of an inline modifier stands for.
	Modifier func(c byte) (Options, bool)
	// LineTerminators are what the any-character token does not match without DotAll.
	LineTerminators []ast.Range

	table   [256]token
	escapes [2][256]*Escape // Outside and inside a class.
}

type token uint8

const (
	tokenLiteral token = iota
	tokenGroupOpen
	tokenGroupClose
	tokenAlternate
	tokenStar
	tokenPlus
	tokenQuest
	tokenRepeatOpen
	tokenBegin
	tokenEnd
	tokenAny
	tokenClass
	tokenEscape
	tokenBare // A closing bracket or brace that a Strict syntax does not take as a character.
)

// EscapeKind tells which field of an Escape applies.
type EscapeKind uint8

const (
	EscapeRune EscapeKind = iota
	EscapeSet
	EscapeAssert
	EscapeRead
	EscapeInvalid
	EscapeReadSet
	EscapeReference
	EscapeQuote // What follows stands for itself up to the end given in Name.
)

type Escape struct {
	Kind EscapeKind
	Rune rune
	Set  []ast.Range
	// Strings is what a set holds besides the characters of Set, each string of none or of two or more characters.
	Strings []string
	Negate  bool
	// FoldSet, when not nil, takes the place of Set while case is ignored.
	FoldSet []ast.Range
	Assert  ast.Assertion
	Read    func(c *Cursor) (rune, error) // Called just after the letter of the escape.
	// ReadSet returns an Escape of which only what a set needs is used.
	ReadSet func(c *Cursor) (Escape, error)
	// ReadReference is only for outside a class.
	ReadReference func(c *Cursor) (Reference, error)
	Name          string // What is not valid, or what ends a quotation.
}

// Reference is to a group by Number or by Name. With neither, what was read is the character Rune.
type Reference struct {
	Number int
	Name   string
	Rune   rune
}

// Extension is the zero value for what is not an extension.
type Extension struct {
	NonCapturing bool
	Named        bool
	Look         bool // A lookahead, or a lookbehind with Behind.
	Behind       bool
	Negate       bool // The look is for what must not match.

	bare bool // Set by the parser for a modifier without a body.
}

// Spec is the definition of a dialect, the same for every pattern of it.
type Spec struct {
	Syntax   Syntax
	Rules    ast.Rules
	Template func(c *TemplateCursor)
	// TemplateMarks are the bytes that give a template a meaning beyond itself. A template without them is read as one
	// text, so it need not be read. Empty for a dialect whose template has to be read.
	TemplateMarks string
	// A nil Split leaves the whole text as one part.
	Split func(s *Splitter)
	// Check returns why the settings of a Pattern are not valid for the dialect, or nil. A nil Check accepts them all.
	Check func(settings uint32) error
}

// NewSpec prepares what Parse needs, so a Spec is to be made here and then not changed.
func NewSpec(spec Spec) *Spec {
	s := &spec.Syntax
	s.table['^'], s.table['$'], s.table['.'] = tokenBegin, tokenEnd, tokenAny
	s.table['['], s.table['\\'] = tokenClass, tokenEscape
	for b, t := range map[byte]token{
		s.GroupOpen: tokenGroupOpen, s.GroupClose: tokenGroupClose, s.Alternate: tokenAlternate,
		s.Star: tokenStar, s.Plus: tokenPlus, s.Quest: tokenQuest, s.RepeatOpen: tokenRepeatOpen,
	} {
		if b != 0 {
			s.table[b] = t
		}
	}
	if s.Strict {
		s.table[']'], s.table[s.RepeatClose] = tokenBare, tokenBare
	}
	// Avoids a call and a copy for each escape while parsing.
	for inClass := range s.escapes {
		for b := range s.escapes[inClass] {
			if escape, known := s.Escape(byte(b), inClass == 1); known {
				s.escapes[inClass][b] = &escape
			}
		}
	}
	return &spec
}

// Pattern is an expression with the definition of its dialect and what the caller chose for it.
type Pattern struct {
	expr     string
	spec     *Spec
	options  Options // In effect at the start of the expression.
	settings uint32  // Means what the dialect of spec says.
}

// NewPattern is here, not in the root package, so that only this module can make a Pattern
// while the tree is internal.
func NewPattern(expr string, spec *Spec, options Options, settings uint32) Pattern {
	return Pattern{expr: expr, spec: spec, options: options, settings: settings}
}

// SpecOf is a function, not a method, so that the root package's alias of Pattern does not publish it.
// The zero Pattern has no Spec.
func SpecOf(p Pattern) (*Spec, bool) {
	return p.spec, p.spec != nil
}

// SettingsOf is a function for the same reason as SpecOf.
func SettingsOf(p Pattern) uint32 { return p.settings }

func (p Pattern) String() string { return p.expr }
