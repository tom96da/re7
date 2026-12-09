// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import (
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/tom96da/re7/internal/ast"
	"github.com/tom96da/re7/internal/parse"
	"github.com/tom96da/re7/internal/ucd"
)

// maxClassDepth bounds how deep classes are nested.
const maxClassDepth = 1000

const (
	syntaxCharacters   = "()[]{}/-|"
	reservedCharacters = "&-!#%,:;<=>@`~"
	doubledCharacters  = "&!#$%*+,.:;<=>?@^`~"
)

// classSet is what a class holds: characters, and strings of none or of two or more characters.
type classSet struct {
	ranges  []ast.Range
	strings []string // In order, each once.
}

func (a classSet) union(b classSet) classSet {
	return classSet{parse.Union(a.ranges, b.ranges), unionStrings(a.strings, b.strings)}
}

func (a classSet) intersect(b classSet) classSet {
	ranges := parse.Complement(parse.Union(parse.Complement(a.ranges), parse.Complement(b.ranges)))
	return classSet{ranges, filterStrings(a.strings, func(s string) bool { return slices.Contains(b.strings, s) })}
}

func (a classSet) subtract(b classSet) classSet {
	ranges := parse.Complement(parse.Union(parse.Complement(a.ranges), b.ranges))
	return classSet{ranges, filterStrings(a.strings, func(s string) bool { return !slices.Contains(b.strings, s) })}
}

func filterStrings(strs []string, keep func(string) bool) []string {
	return slices.DeleteFunc(slices.Clone(strs), func(s string) bool { return !keep(s) })
}

func unionStrings(a, b []string) []string {
	all := slices.Concat(a, b)
	slices.Sort(all)
	return slices.Compact(all)
}

func (a classSet) node(fold bool) *ast.Node { return parse.SetNode(a.ranges, a.strings, fold) }

// classReader reads a class of the v flag, whose sets can be nested and have operations and strings.
// With case ignored every set is closed over case first, as the specification does before it operates.
type classReader struct {
	c     *parse.Cursor
	fold  bool
	depth int
}

func readClassSet(c *parse.Cursor, fold bool) (*ast.Node, error) {
	r := &classReader{c: c, fold: fold}
	set, _, err := r.nested()
	if err != nil {
		return nil, err
	}
	return set.node(fold), nil
}

// nested reads a class after its opening bracket. The flag tells whether it may hold strings.
func (r *classReader) nested() (classSet, bool, error) {
	r.depth++
	if r.depth > maxClassDepth {
		return classSet{}, false, r.fail("class is nested too deeply")
	}
	defer func() { r.depth-- }()
	negate := r.c.Eat("^")
	set, may, err := r.expression()
	if err != nil || !negate {
		return set, may, err
	}
	if may {
		return classSet{}, false, r.fail("negated class may have strings")
	}
	return classSet{ranges: parse.Complement(set.ranges)}, false, nil
}

func (r *classReader) expression() (classSet, bool, error) {
	if r.c.Eat("]") {
		return classSet{}, false, nil
	}
	set, may, isRange, err := r.item()
	if err != nil {
		return classSet{}, false, err
	}
	for _, operator := range []string{"&&", "--"} {
		if r.c.Eat(operator) {
			if isRange {
				return classSet{}, false, r.fail("range in a class operation")
			}
			return r.operation(set, may, operator)
		}
	}
	return r.union(set, may)
}

func (r *classReader) union(set classSet, may bool) (classSet, bool, error) {
	for !r.c.Eat("]") {
		if r.at("&&") || r.at("--") {
			return classSet{}, false, r.fail("class operation mixed with others")
		}
		next, nextMay, _, err := r.item()
		if err != nil {
			return classSet{}, false, err
		}
		set, may = set.union(next), may || nextMay
	}
	return set, may, nil
}

// operation reads the operands that follow the first and the operator, through the closing bracket.
func (r *classReader) operation(set classSet, may bool, operator string) (classSet, bool, error) {
	for {
		if next, _ := r.c.Peek(); operator == "&&" && next == '&' {
			return classSet{}, false, r.fail("invalid class intersection")
		}
		operand, operandMay, isRange, err := r.item()
		if err != nil {
			return classSet{}, false, err
		}
		if isRange {
			return classSet{}, false, r.fail("range in a class operation")
		}
		if operator == "&&" {
			set, may = set.intersect(operand), may && operandMay
		} else {
			set = set.subtract(operand)
		}
		switch {
		case r.c.Eat("]"):
			return set, may, nil
		case r.c.Eat(operator):
		default:
			return classSet{}, false, r.fail("invalid class operation")
		}
	}
}

func (r *classReader) at(token string) bool {
	pos := r.c.Pos()
	defer r.c.Reset(pos)
	return r.c.Eat(token)
}

// item reads an operand or a range, and tells whether it is a range.
func (r *classReader) item() (classSet, bool, bool, error) {
	next, found := r.c.Peek()
	if !found {
		return classSet{}, false, false, r.fail("missing ]")
	}
	if next == '[' {
		r.c.Eat("[")
		set, may, err := r.nested()
		return set, may, false, err
	}
	if next == '\\' {
		if set, may, handled, err := r.escapedSet(); handled || err != nil {
			return set, may, false, err
		}
	}
	low, err := r.character()
	if err != nil {
		return classSet{}, false, false, err
	}
	high, isRange := low, false
	if r.at("-") && !r.at("--") {
		r.c.Eat("-")
		if high, err = r.character(); err != nil {
			return classSet{}, false, false, err
		}
		if low > high {
			return classSet{}, false, false, r.fail("range out of order in character class")
		}
		isRange = true
	}
	return r.characters(low, high), false, isRange, nil
}

func (r *classReader) characters(low, high rune) classSet {
	ranges := []ast.Range{{Lo: low, Hi: high}}
	if r.fold {
		ranges = saturate(ranges)
	}
	return classSet{ranges: ranges}
}

// escapedSet reads \q{}, or a class escape such as \d or \p{}, which is not a character, if one is next.
func (r *classReader) escapedSet() (classSet, bool, bool, error) {
	pos := r.c.Pos()
	r.c.Eat("\\")
	next, _ := r.c.Peek()
	switch next {
	case 'q':
		r.c.Rune()
		set, may, err := r.strings()
		return set, may, true, err
	case 'd', 'D', 's', 'S', 'w', 'W':
		r.c.Rune()
		escape, _ := strictEscape(next, true)
		return r.set(escape.Set, escape.Negate), false, true, nil
	case 'p', 'P':
		r.c.Rune()
		set, strs, err := setOfProperty(r.c)
		switch {
		case err != nil:
			return classSet{}, false, true, err
		case strs && next == 'P':
			return classSet{}, false, true, r.fail("negated property of strings")
		case strs:
			set.ranges = r.set(set.ranges, false).ranges
			return set, true, true, nil
		}
		return r.set(set.ranges, next == 'P'), false, true, nil
	}
	r.c.Reset(pos)
	return classSet{}, false, false, nil
}

// set is the characters of a class escape, or all the others.
func (r *classReader) set(ranges []ast.Range, negate bool) classSet {
	if r.fold {
		ranges = saturate(ranges)
	}
	if negate {
		return classSet{ranges: parse.Complement(ranges)}
	}
	return classSet{ranges: parse.Union(ranges)}
}

// strings reads {a|bc|} after \q.
func (r *classReader) strings() (classSet, bool, error) {
	var set classSet
	may := false
	if !r.c.Eat("{") {
		return set, may, r.fail("invalid class string disjunction")
	}
	for done := false; !done; {
		chars, err := r.classString()
		if err != nil {
			return set, may, err
		}
		if len(chars) == 1 {
			set = set.union(r.characters(chars[0], chars[0]))
		} else {
			set, may = set.union(r.text(chars)), true
		}
		if done = r.c.Eat("}"); !done {
			r.c.Eat("|")
		}
	}
	return set, may, nil
}

func (r *classReader) classString() ([]rune, error) {
	var chars []rune
	for next, found := r.c.Peek(); next != '|' && next != '}'; next, found = r.c.Peek() {
		if !found {
			return nil, r.fail("invalid class string disjunction")
		}
		char, err := r.character()
		if err != nil {
			return nil, err
		}
		chars = append(chars, char)
	}
	return chars, nil
}

// text is the set of the one string of chars, which case folding makes the same as its variants.
func (r *classReader) text(chars []rune) classSet {
	if r.fold {
		for i, char := range chars {
			chars[i] = fold(char)
		}
	}
	return classSet{strings: []string{string(chars)}}
}

func (r *classReader) fail(msg string) error {
	return r.c.Fail(msg) //nolint:wrapcheck // already a *re7.SyntaxError
}

func (r *classReader) character() (rune, error) {
	next, found := r.c.Peek()
	switch {
	case !found:
		return 0, r.fail("missing ]")
	case next == '\\':
		r.c.Eat("\\")
		return r.escaped()
	case strings.IndexByte(syntaxCharacters, next) >= 0:
		return 0, r.fail("invalid character in class")
	}
	char := r.c.CodePoint()
	if strings.IndexByte(doubledCharacters, next) >= 0 && r.at(string(next)) {
		return 0, r.fail("invalid doubled punctuator in class")
	}
	return char, nil
}

func (r *classReader) escaped() (rune, error) {
	next, found := r.c.Peek()
	if !found {
		return 0, r.fail("invalid escape")
	}
	r.c.Rune()
	if strings.IndexByte(reservedCharacters, next) >= 0 {
		return rune(next), nil
	}
	escape, known := strictEscape(next, true)
	switch {
	case known && escape.Kind == parse.EscapeRune:
		return escape.Rune, nil
	case known && escape.Kind == parse.EscapeRead:
		return escape.Read(r.c) //nolint:wrapcheck // already a *re7.SyntaxError
	}
	return 0, r.fail("invalid escape in class")
}

// propertyOfStrings is what a property of strings holds, or false if name is not one.
func propertyOfStrings(name string) (classSet, bool) {
	if known, found := lazyStringProperties.Load(name); found {
		return known.(classSet), true //nolint:forcetypeassert // only this function stores
	}
	var sequences []string
	if name == "RGI_Emoji" {
		for _, kind := range []string{
			"Basic_Emoji", "Emoji_Keycap_Sequence", "RGI_Emoji_Flag_Sequence", "RGI_Emoji_Modifier_Sequence",
			"RGI_Emoji_Tag_Sequence", "RGI_Emoji_ZWJ_Sequence",
		} {
			more, _ := ucd.Sequences(kind)
			sequences = append(sequences, more...)
		}
	} else {
		var found bool
		if sequences, found = ucd.Sequences(name); !found {
			return classSet{}, false
		}
	}
	var set classSet
	for _, sequence := range sequences {
		if char, width := utf8.DecodeRuneInString(sequence); width == len(sequence) {
			set.ranges = append(set.ranges, ast.Range{Lo: char, Hi: char})
		} else {
			set.strings = append(set.strings, sequence)
		}
	}
	set.ranges = parse.Union(set.ranges)
	known, _ := lazyStringProperties.LoadOrStore(name, set)
	return known.(classSet), true //nolint:forcetypeassert // only this function stores
}

//nolint:gochecknoglobals // not built for each pattern
var lazyStringProperties sync.Map

// setOfProperty reads what follows \p. The flag tells whether it is a property of strings.
func setOfProperty(c *parse.Cursor) (classSet, bool, error) {
	pos := c.Pos()
	named, found := c.Property()
	c.Reset(pos)
	if found && !named.HasValue {
		if set, ok := propertyOfStrings(named.Name); ok {
			c.Property()
			return set, true, nil
		}
	}
	escape, err := property(c)
	return classSet{ranges: escape.Set}, false, err
}

// setsEscape reads an escape as the v flag does, where \p can name a property of strings but \P cannot.
func setsEscape(c byte, inClass bool) (parse.Escape, bool) {
	if c == 'p' || c == 'P' {
		read := func(cursor *parse.Cursor) (parse.Escape, error) {
			set, strs, err := setOfProperty(cursor)
			if strs && c == 'P' {
				return parse.Escape{}, cursor.Fail("negated property of strings")
			}
			return parse.Escape{Set: set.ranges, Strings: set.strings, Negate: c == 'P'}, err
		}
		return parse.Escape{Kind: parse.EscapeReadSet, ReadSet: read}, true
	}
	return strictEscape(c, inClass)
}
