// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

// Command gen writes the tables of package ucd from the Unicode Character Database.
package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"io"
	"log"
	"maps"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	sequencesFile = "emoji-sequences.txt"
	zwjFile       = "emoji-zwj-sequences.txt"
	base          = "https://www.unicode.org/Public/"
	timeout       = 2 * time.Minute
	mode          = 0o644
	// The count of fields of an unconditional line of SpecialCasing.txt, its empty last one included.
	casingFields = 5
)

var errChanged = errors.New("the file is not the one this program was written against")

type span struct{ low, high rune }

type generator struct {
	version string
	files   map[string][]byte
}

func main() {
	version := flag.String("version", "", "Unicode version")
	tag := flag.String("tag", "", "build constraint of the file")
	out := flag.String("out", "", "file to write")
	flag.Parse()
	if err := run(*version, *tag, *out); err != nil {
		log.Fatal(err) //nolint:forbidigo // a command reports its failure
	}
}

// binaryFiles lists, for each file, the binary properties taken from it. Go's unicode package has the
// others that ECMAScript asks for.
func binaryFiles() map[string][]string {
	return map[string][]string{
		"DerivedCoreProperties.txt": {
			"Alphabetic", "Case_Ignorable", "Cased", "Changes_When_Casefolded", "Changes_When_Casemapped",
			"Changes_When_Lowercased", "Changes_When_Titlecased", "Changes_When_Uppercased",
			"Default_Ignorable_Code_Point", "Grapheme_Base", "Grapheme_Extend", "ID_Continue", "ID_Start",
			"Lowercase", "Math", "Uppercase", "XID_Continue", "XID_Start",
		},
		"DerivedNormalizationProps.txt":         {"Changes_When_NFKC_Casefolded"},
		"extracted/DerivedBinaryProperties.txt": {"Bidi_Mirrored"},
		"emoji/emoji-data.txt": {
			"Emoji", "Emoji_Component", "Emoji_Modifier", "Emoji_Modifier_Base", "Emoji_Presentation",
			"Extended_Pictographic",
		},
	}
}

// sums are the SHA-256 of the files, so that a file that was changed upstream stops the program.
func sums() map[string]string {
	return map[string]string{
		"15.0.0/DerivedCoreProperties.txt":             "d367290bc0867e6b484c68370530bdd1a08b6b32404601b8c7accaf83e05628d",
		"15.0.0/DerivedNormalizationProps.txt":         "d5687a48c95c7d6e1ec59cb29c0f2e8b052018eb069a4371b7368d0561e12a29",
		"15.0.0/extracted/DerivedBinaryProperties.txt": "f10a35451429137f7348825f22d624b6390c526ead3d8e756d2af9e5ed5b2b67",
		"15.0.0/emoji/emoji-data.txt":                  "29071dba22c72c27783a73016afb8ffaeb025866740791f9c2d0b55cc45a3470",
		"15.0.0/PropertyAliases.txt":                   "e4935149af407fa455901832b710bccb63d2453e46d09190e234d019bcfbba45",
		"15.0.0/PropertyValueAliases.txt":              "13a7666843abea5c6b7eb8c057c57ab9bb2ba96cfc936e204224dd67d71cafad",
		"15.0.0/ScriptExtensions.txt":                  "7e07313d9d0bee42220c476b64485995130ae30917bbcf7780b602d677d7e33f",
		"15.0.0/emoji-sequences.txt":                   "5c2222d8a432d896a031a68c2f54b04fbf47b0fce2e69853f1eb8a3e945eb56d",
		"15.0.0/emoji-zwj-sequences.txt":               "fe357f9117b7746676063765d587137edf9b25903a792bd54935bf0856791182",
		"15.0.0/SpecialCasing.txt":                     "78b29c64b5840d25c11a9f31b665ee551b8a499eca6c70d770fcad7dd710f494",
		"17.0.0/DerivedCoreProperties.txt":             "24c7fed1195c482faaefd5c1e7eb821c5ee1fb6de07ecdbaa64b56a99da22c08",
		"17.0.0/DerivedNormalizationProps.txt":         "71fd6a206a2c0cdd41feb6b7f656aa31091db45e9cedc926985d718397f9e488",
		"17.0.0/extracted/DerivedBinaryProperties.txt": "13dd09d35a9377e33eb388a01e6581d4bfec6b2685316078c341982fa444071a",
		"17.0.0/emoji/emoji-data.txt":                  "2cb2bb9455cda83e8481541ecf5b6dfda66a3bb89efa3fa7c5297eccf607b72b",
		"17.0.0/PropertyAliases.txt":                   "4441f573caf952ffece1d7c892e7715bd7136dfc26f96eb6f268bf1e474715fb",
		"17.0.0/PropertyValueAliases.txt":              "64e9a5f76f7a1e8b5a47d6a1f9a26522a251208f5276bdfa1559dac7cf2e827a",
		"17.0.0/ScriptExtensions.txt":                  "ec2107e58825a1586acee8e0911ce18260394ac8b87e535ca325f1ccbeb06bc6",
		"17.0.0/emoji-sequences.txt":                   "12cc8267dc33cbd11ed32bcf6fc5dc2ad9c7a77bae1bdfba2f41b1b9b3ead8dd",
		"17.0.0/emoji-zwj-sequences.txt":               "5b25441daed2322b068c5e70cda522946a4f0274df864445a1965a92e5fc5cad",
		"17.0.0/SpecialCasing.txt":                     "efc25faf19de21b92c1194c111c932e03d2a5eaf18194e33f1156e96de4c9588",
	}
}

// sequenceFiles are the files of emoji sequences, and where each is on the server for a version.
func sequenceFiles(version string) map[string]string {
	if version == "15.0.0" {
		return map[string]string{
			sequencesFile: base + "emoji/15.0/emoji-sequences.txt",
			zwjFile:       base + "emoji/15.0/emoji-zwj-sequences.txt",
		}
	}
	return map[string]string{
		sequencesFile: base + version + "/emoji/emoji-sequences.txt",
		zwjFile:       base + version + "/emoji/emoji-zwj-sequences.txt",
	}
}

func run(version, tag, out string) error {
	gen := &generator{version: version, files: map[string][]byte{}}
	names := slices.Collect(maps.Keys(binaryFiles()))
	names = append(names, "PropertyAliases.txt", "PropertyValueAliases.txt", "ScriptExtensions.txt",
		"SpecialCasing.txt")
	for _, name := range names {
		if err := gen.fetch(name); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	for name, url := range sequenceFiles(version) {
		if err := gen.fetchURL(name, url); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	source, err := format.Source(gen.render(tag))
	if err != nil {
		return fmt.Errorf("format: %w", err)
	}
	if err := os.WriteFile(out, source, mode); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	return nil
}

func (g *generator) fetch(name string) error {
	return g.fetchURL(name, base+g.version+"/ucd/"+name)
}

func (g *generator) fetchURL(name, url string) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return fmt.Errorf("request: %w", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("get: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return fmt.Errorf("read: %w", err)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != sums()[g.version+"/"+name] {
		return errChanged
	}
	g.files[name] = data
	return nil
}

// records calls yield with the fields of each data line of a file.
func (g *generator) records(name string, yield func(fields []string)) {
	scanner := bufio.NewScanner(bytes.NewReader(g.files[name]))
	for scanner.Scan() {
		line, _, _ := strings.Cut(scanner.Text(), "#")
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, ";")
		for i := range fields {
			fields[i] = strings.TrimSpace(fields[i])
		}
		yield(fields)
	}
}

func parseSpan(text string) span {
	low, high, isRange := strings.Cut(text, "..")
	if !isRange {
		high = low
	}
	first, err1 := strconv.ParseInt(low, 16, 32)
	last, err2 := strconv.ParseInt(high, 16, 32)
	if err := errors.Join(err1, err2); err != nil {
		log.Fatal(err) //nolint:forbidigo,revive // a command reports its failure, and ends there
	}
	return span{rune(first), rune(last)}
}

func merge(spans []span) []span {
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.low, b.low) })
	var out []span
	for _, s := range spans {
		if n := len(out); n > 0 && s.low <= out[n-1].high+1 {
			out[n-1].high = max(out[n-1].high, s.high)
			continue
		}
		out = append(out, s)
	}
	return out
}

func (g *generator) binary() map[string][]span {
	out := map[string][]span{}
	for file, wanted := range binaryFiles() {
		g.records(file, func(fields []string) {
			if len(fields) == 2 && slices.Contains(wanted, fields[1]) {
				out[fields[1]] = append(out[fields[1]], parseSpan(fields[0]))
			}
		})
	}
	return out
}

// aliases maps every other name of a property, or of a script, to its long name.
func (g *generator) aliases() (map[string]string, map[string]string) {
	properties, scripts := map[string]string{}, map[string]string{}
	g.records("PropertyAliases.txt", func(fields []string) {
		for _, other := range append([]string{fields[0]}, fields[2:]...) {
			if other != fields[1] {
				properties[other] = fields[1]
			}
		}
	})
	g.records("PropertyValueAliases.txt", func(fields []string) {
		if fields[0] != "sc" {
			return
		}
		for _, other := range append([]string{fields[1]}, fields[3:]...) {
			if other != fields[2] {
				scripts[other] = fields[2]
			}
		}
	})
	return properties, scripts
}

// extensions returns, by script, the code points that Script_Extensions gives to it, and in listed all
// the code points that have a list of their own.
func (g *generator) extensions(scripts map[string]string) (map[string][]span, []span) {
	given := map[string][]span{}
	var listed []span
	g.records("ScriptExtensions.txt", func(fields []string) {
		points := parseSpan(fields[0])
		listed = append(listed, points)
		for short := range strings.FieldsSeq(fields[1]) {
			long, ok := scripts[short]
			if !ok {
				long = short
			}
			given[long] = append(given[long], points)
		}
	})
	return given, listed
}

func (g *generator) render(tag string) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "// Code generated by gen from the Unicode Character Database %s. DO NOT EDIT.\n\n", g.version)
	b.WriteString("// Copyright © 1991-2026 Unicode, Inc.\n// SPDX-License-Identifier: Unicode-3.0\n\n")
	fmt.Fprintf(&b, "//go:build %s\n\npackage ucd\n\n", tag)
	b.WriteString("import \"github.com/tom96da/re7/internal/ast\"\n\n")
	fmt.Fprintf(&b, "// Version is the Unicode version of the tables.\nconst Version = %q\n\n", g.version)

	binary := g.binary()
	properties, scripts := g.aliases()
	given, listed := g.extensions(scripts)
	writeLookup(&b, "Binary", "binary", "Binary returns a binary property by its long name.", binary)
	writeLookup(&b, "ScriptExtension", "scx",
		"ScriptExtension returns the listed code points that have the script among their extensions.", given)
	writeRanges(&b, "listedExtensions", merge(listed))
	b.WriteString("// ListedExtensions returns the code points whose extensions are not their script alone.\n")
	b.WriteString("func ListedExtensions() []ast.Range { return listedExtensions }\n\n")
	g.writeMultiUpper(&b)
	writeNames(&b, "PropertyName", "PropertyName returns the long name for another name of a property.", properties)
	writeNames(&b, "ScriptName", "ScriptName returns the long name of a script for another of its names.", scripts)
	g.writeStrings(&b)
	return b.Bytes()
}

// writeMultiUpper writes the characters whose uppercase, in any context, is more than one character.
func (g *generator) writeMultiUpper(b *bytes.Buffer) {
	var spans []span
	g.records("SpecialCasing.txt", func(fields []string) {
		// A fifth field that is not empty is a condition.
		if len(fields) == casingFields && fields[casingFields-1] == "" && len(strings.Fields(fields[3])) > 1 {
			spans = append(spans, parseSpan(fields[0]))
		}
	})
	writeRanges(b, "multiUpper", merge(spans))
	b.WriteString("// MultiUpper returns the characters whose uppercase is more than one character.\n")
	b.WriteString("func MultiUpper() []ast.Range { return multiUpper }\n\n")
}

// writeSequences writes the strings as their code points, each ending with 0, which no string has, and named as the
// file names it.
func writeSequences(b *bytes.Buffer, name string, held *ofStrings) {
	fmt.Fprintf(b, "var %s = []rune{\n", name)
	for i, points := range held.strings {
		for _, point := range points {
			fmt.Fprintf(b, "%#x, ", point)
		}
		fmt.Fprintf(b, "0, // %s\n", held.names[i])
	}
	b.WriteString("}\n\n")
}

// writeRanges writes a variable, not a function that builds it, so that the data is static.
func writeRanges(b *bytes.Buffer, name string, spans []span) {
	fmt.Fprintf(b, "var %s = []ast.Range{\n", name)
	for _, s := range spans {
		fmt.Fprintf(b, "{Lo: %#x, Hi: %#x},\n", s.low, s.high)
	}
	b.WriteString("}\n\n")
}

func writeLookup(b *bytes.Buffer, function, prefix, doc string, tables map[string][]span) {
	names := slices.Sorted(maps.Keys(tables))
	for _, name := range names {
		writeRanges(b, prefix+strings.ReplaceAll(name, "_", ""), merge(tables[name]))
	}
	fmt.Fprintf(b, "// %s\nfunc %s(name string) ([]ast.Range, bool) {\nswitch name {\n", doc, function)
	for _, name := range names {
		fmt.Fprintf(b, "case %q:\nreturn %s%s, true\n", name, prefix, strings.ReplaceAll(name, "_", ""))
	}
	b.WriteString("}\nreturn nil, false\n}\n\n")
}

func writeNames(b *bytes.Buffer, function, doc string, names map[string]string) {
	fmt.Fprintf(b, "// %s\nfunc %s(other string) (string, bool) {\nswitch other {\n", doc, function)
	for _, other := range slices.Sorted(maps.Keys(names)) {
		fmt.Fprintf(b, "case %q:\nreturn %q, true\n", other, names[other])
	}
	b.WriteString("}\nreturn \"\", false\n}\n\n")
}

// sequenceTypes are the kinds of emoji sequences that ECMAScript has as properties of strings, besides RGI_Emoji,
// which is all of them.
func sequenceTypes() []string {
	return []string{
		"Basic_Emoji", "Emoji_Keycap_Sequence", "RGI_Emoji_Flag_Sequence", "RGI_Emoji_Modifier_Sequence",
		"RGI_Emoji_Tag_Sequence", "RGI_Emoji_ZWJ_Sequence",
	}
}

// ofStrings holds the characters of a property of strings that stand alone, and its strings of two or more characters.
type ofStrings struct {
	chars   []span
	strings [][]rune
	names   []string // The name that the file gives each string.
}

// sequences returns what each kind of emoji sequence holds, in the order of the files.
func (g *generator) sequences() map[string]*ofStrings {
	out := map[string]*ofStrings{}
	for _, kind := range sequenceTypes() {
		out[kind] = &ofStrings{}
	}
	for _, file := range []string{sequencesFile, zwjFile} {
		g.records(file, func(fields []string) {
			if len(fields) < 2 || out[fields[1]] == nil {
				return
			}
			held := out[fields[1]]
			if strings.Contains(fields[0], "..") {
				held.chars = append(held.chars, parseSpan(fields[0]))
				return
			}
			var points []rune
			for text := range strings.FieldsSeq(fields[0]) {
				points = append(points, parseSpan(text).low)
			}
			if len(points) == 1 {
				held.chars = append(held.chars, span{points[0], points[0]})
				return
			}
			held.strings = append(held.strings, points)
			held.names = append(held.names, fields[2])
		})
	}
	return out
}

// writeStrings writes the properties of strings. The strings of a property are code points in one list, which is
// smaller than as many lists, and are made into strings on first use. RGI_Emoji joins the others then, as it is all
// of them.
func (g *generator) writeStrings(b *bytes.Buffer) {
	held := g.sequences()
	var all []span
	for _, kind := range sequenceTypes() {
		id := strings.ReplaceAll(kind, "_", "")
		writeRanges(b, "chars"+id, merge(held[kind].chars))
		all = append(all, held[kind].chars...)
		writeSequences(b, "strings"+id, held[kind])
		fmt.Fprintf(b, "var split%s lazyStrings\n\n", id)
	}
	writeRanges(b, "charsRGIEmoji", merge(all))
	b.WriteString("var splitRGIEmoji lazyStrings\n\n")
	b.WriteString("// OfStrings returns the characters and the strings of a property of strings by its name.\n")
	b.WriteString("func OfStrings(name string) ([]ast.Range, []string, bool) {\nswitch name {\n")
	parts := make([]string, 0, len(sequenceTypes()))
	for _, kind := range sequenceTypes() {
		id := strings.ReplaceAll(kind, "_", "")
		part := fmt.Sprintf("split%s.split(strings%s)", id, id)
		parts = append(parts, part)
		fmt.Fprintf(b, "case %q:\nreturn chars%s, %s, true\n", kind, id, part)
	}
	b.WriteString("case \"RGI_Emoji\":\nreturn charsRGIEmoji, splitRGIEmoji.join(func() [][]string {\n")
	fmt.Fprintf(b, "return [][]string{\n%s,\n}\n}), true\n", strings.Join(parts, ",\n"))
	b.WriteString("}\nreturn []ast.Range(nil), []string(nil), false\n}\n\n")
}
