# re7

A fast regular expression engine for Go that picks the algorithm per pattern.

## Usage

```sh
go get github.com/tom96da/re7
```

### The syntax of Go's regexp

A string is a pattern in the syntax of Go's regexp, and a `*re7.Regexp` has the methods of `*regexp.Regexp`.

```go
package main

import (
	"fmt"
	"log"
	"unicode/utf16"

	"github.com/tom96da/re7"
)

// MustCompile is for a pattern known to be valid, and panics if it is not.
var date = re7.MustCompile(`(\d{4})-(\d{2})-(\d{2})`)

func main() {
	re, err := re7.Compile(`(\w+)@(\w+)\.com`)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(re.FindAllString("alice@example.com, bob@test.com", -1)) // [alice@example.com bob@test.com]
	fmt.Println(re.ReplaceAllString("alice@example.com", "$2: $1"))      // example: alice
	fmt.Println(date.FindStringSubmatch("due 2026-12-10"))               // [2026-12-10 2026 12 10]

	// The same regexp searches UTF-16 text, with indexes in code units, and Latin-1 text with Latin1.
	text := utf16.Encode([]rune("😀 due 2026-12-10"))
	fmt.Println(date.UTF16().FindIndex(text)) // [7 17]
}
```

### ECMAScript

The `es` package follows the ECMAScript specification, also where V8 differs from it, as for the `v` flag with `i`.

- `re7.Compile(es.Pattern(expr, flags...))` gives a `*re7.Regexp`, with the methods of Go's regexp.
- `es.Compile(expr, flags...)`, `es.RegExp(pattern, flags)` and `es.RegExpLiteral(literal)` give a `*es.Regexp`, which
  works as `RegExp` of JavaScript does, on UTF-16 text as JavaScript strings are, or on Latin-1 text.

```go
package main

import (
	"fmt"
	"log"
	"unicode/utf16"

	"github.com/tom96da/re7"
	"github.com/tom96da/re7/es"
)

func main() {
	price := re7.MustCompile(es.Pattern(`(?<=\$)\d+(?:\.\d\d)?`))
	fmt.Println(price.FindAllString("Tea $3.50, cake $4", -1)) // [3.50 4]

	re, err := es.Compile(`(?<year>\d{4})-(?<month>\d{2})`, es.Global) // or es.RegExpLiteral(`/.../g`)
	if err != nil {
		log.Fatal(err)
	}
	text := utf16.Encode([]rune("2026-12 and 2027-01"))
	for m := range re.UTF16().MatchAll(text) {
		fmt.Println(m.Index, string(utf16.Decode(m.Items[0]))) // 0 2026-12, then 12 2027-01
	}
	out := re.UTF16().Replace(text, utf16.Encode([]rune("$<month>/$<year>")))
	fmt.Println(string(utf16.Decode(out))) // 12/2026 and 01/2027
}
```

## Compared with regexp and regexp2

The numbers come from [rebar](https://github.com/BurntSushi/rebar), run on one core of an Intel Core i7-14650HX
with re7 v0.0.3, Go 1.27.4 and regexp2 v2.14.0. Each engine is compared only on the benchmarks that all three pass.

### Speed

The speed ratio is the time of an engine divided by the time of the fastest of the three on each benchmark, as the
geometric mean over the benchmarks, so 1.00 would mean the fastest everywhere. Lower is better. In parentheses is how
many times as fast as regexp re7 is.

|                                  |             re7 | regexp | regexp2 |
| -------------------------------- | --------------: | -----: | ------: |
| Search, 260 benchmarks           | **1.03** (6.7×) |   6.88 |    6.64 |
| Compile, 24 benchmarks           | **1.19** (1.2×) |   1.38 |    3.03 |
| Searches where it is the fastest |         **226** |     16 |      18 |

re7 is faster than regexp on 241 of the 260 searches. With ECMAScript patterns, re7 and regexp2 with its `ECMAScript`
option give speed ratios of 1.01 and 5.78 over 259 benchmarks, so re7 is 5.7× as fast.

### Throughput

How much text is searched in one second. Higher is better. In parentheses is how many times as fast as regexp re7 is.

| What is searched                                 |                  re7 |        regexp |   regexp2 |
| ------------------------------------------------ | -------------------: | ------------: | --------: |
| `Sherlock Holmes` in English text                | **15.8 GB/s** (3.8×) |     4.17 GB/s |  502 MB/s |
| The same, ignoring case                          |   **476 MB/s** (11×) |     45.3 MB/s |  300 MB/s |
| Any of five names                                |  **2.33 GB/s** (88×) |     26.4 MB/s |  396 MB/s |
| Any of five names in Russian, ignoring case      |   **214 MB/s** (18×) |     11.8 MB/s | 67.6 MB/s |
| Words of 12 letters or digits or more in English |  **311 MB/s** (6.4×) |     49.0 MB/s | 37.6 MB/s |
| AWS access keys                                  |  **702 MB/s** (6.5×) |      107 MB/s |  602 MB/s |
| 10 to 100 capitalized words in a row             |  **554 MB/s** (9.9×) |     56.3 MB/s |  120 MB/s |
| `# noqa` comments of a Python linter             |   **429 MB/s** (13×) |     33.2 MB/s | 34.4 MB/s |
| Tokens of a lexer, as one alternation            | **3.00 MB/s** (9.0×) |     0.33 MB/s | 0.47 MB/s |
| The Cloudflare ReDoS pattern                     |    28.2 MB/s (0.69×) | **40.8 MB/s** |  2.4 MB/s |

### Features

|                                      |                    re7                    | regexp |                       regexp2                        |
| ------------------------------------ | :---------------------------------------: | :----: | :--------------------------------------------------: |
| **Syntax**                           |                                           |        |                                                      |
| Go's regexp                          |                     ✓                     |   ✓    |             close, with the `RE2` option             |
| ECMAScript                           |    ✓ with `es`, including the `v` flag    |        | ✓ with the `ECMAScript` option, without the `v` flag |
| Perl and PCRE                        |                  planned                  |        |              close, in the .NET syntax               |
| POSIX BRE and ERE                    |                  planned                  |        |                                                      |
| Rust's regex                         |                  planned                  |        |                                                      |
| .NET                                 |                                           |        |                          ✓                           |
| **Matching**                         |                                           |        |                                                      |
| Lookahead and lookbehind             |       ✓ with `es`, planned for Perl       |        |                          ✓                           |
| Back references                      |   ✓ with `es`, planned for Perl and BRE   |        |                          ✓                           |
| Atomic groups and possessive repeats |              planned for Perl             |        |                          ✓                           |
| Conditionals                         |                                           |        |                          ✓                           |
| Leftmost-longest matches             |              ✓ with `Longest`             |   ✓    |                                                      |
| Exponential time                     |         avoided, with limits [^1]         | never  |   possible, limited by a stack size and a timeout    |
| **Input**                            |                                           |        |                                                      |
| `string` and `[]byte`                |                     ✓                     |   ✓    |                  ✓ through `compat`                  |
| UTF-16 and Latin-1                   |                     ✓                     |        |                                                      |
| `io.RuneReader`                      |                                           |   ✓    |                  ✓ through `compat`                  |
| **API**                              |                                           |        |                                                      |
| `Longest`                            |                     ✓                     |   ✓    |                                                      |
| `CompilePOSIX`                       |                  planned                  |   ✓    |                                                      |
| The functions and methods of regexp  |            ✓ except those above           |   ✓    |                  ✓ through `compat`                  |
| Timeout of a match                   |                                           |        |                          ✓                           |

[^1]:
    A search that backtracks too long goes on remembering the branches that failed at each position, which keeps
    its time in proportion to the text times the pattern. In a repetition too long to be written out, a failure is
    remembered with the count, and with back references with the spans of their groups, so the time grows with those
    too. Branches read leftward in a lookbehind are not remembered. Neither is anything in a text whose table would
    be over 128 MiB, nor the failures at counts beyond what fits in that.

## License

Licensed under either of

- Apache License, Version 2.0 ([LICENSE-APACHE](LICENSE-APACHE))
- MIT license ([LICENSE-MIT](LICENSE-MIT))

at your option.
