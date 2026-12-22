# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed

- keep using the DFAs after a text made them give up, much faster on the next text ([75c2acb](https://github.com/tom96da/re7/commit/75c2acb))
- run a search with a deep stack on the DFAs, so that its memory does not grow with the text ([e1b91ca](https://github.com/tom96da/re7/commit/e1b91ca))
- bound a `Longest` search by the branches of its pattern, much faster with many repeats ([658364b](https://github.com/tom96da/re7/commit/658364b))
- remember failed branches in a lookbehind, which ends exponential time there ([425b34c](https://github.com/tom96da/re7/commit/425b34c))
- keep one of the empty alternatives, much faster with `Longest` ([d1c2de8](https://github.com/tom96da/re7/commit/d1c2de8))
- test the places of a case-insensitive literal a word of the text at a time ([5ce8bbd](https://github.com/tom96da/re7/commit/5ce8bbd))
- search faster for an ECMAScript `i` pattern without `u` in UTF-8 ([6dbafb5](https://github.com/tom96da/re7/commit/6dbafb5))

### Fixed

- complement `\P{...}` outside a class after ignoring case with the `i` and `v` flags ([99df1df](https://github.com/tom96da/re7/commit/99df1df))

## [0.0.9] - 2026-12-20

### Changed

- search back from the end for a pattern that ends with `$` ([85915b2](https://github.com/tom96da/re7/commit/85915b2))
- check the last characters first for a literal before `$` ([a773476](https://github.com/tom96da/re7/commit/a773476))
- find a literal that follows a part such as `\w+\s+` much faster ([02d994f](https://github.com/tom96da/re7/commit/02d994f))
- look for the least common byte of a literal whose first byte is common ([71a1c7c](https://github.com/tom96da/re7/commit/71a1c7c))
- search much faster for a case-insensitive literal such as `(?i)Sherlock` ([f79f3a4](https://github.com/tom96da/re7/commit/f79f3a4))
- match a case-insensitive literal without testing its characters twice ([e783fd0](https://github.com/tom96da/re7/commit/e783fd0))
- run a longer case-insensitive pattern from just after its literal ([4da9407](https://github.com/tom96da/re7/commit/4da9407))
- allocate less for a call with hooks ([274b51a](https://github.com/tom96da/re7/commit/274b51a))

## [0.0.8] - 2026-12-18

### Added

- add `OnCheckpoint`, `OnMatch` and `OnResult` to listen to a call through `View.Hooks` ([d9c22fb](https://github.com/tom96da/re7/commit/d9c22fb))
- document that a panic of a replacement function leaves the regexp as it was ([7343156](https://github.com/tom96da/re7/commit/7343156))

### Changed

- build the lists of Go's methods in blocks, which need about half the memory and time ([9bb753f](https://github.com/tom96da/re7/commit/9bb753f))
- give up the spare capacity of a replacement result ([4c9cfd5](https://github.com/tom96da/re7/commit/4c9cfd5))
- write a replacement into one block for a text of up to a million units ([a0809cb](https://github.com/tom96da/re7/commit/a0809cb))
- skip reading a replacement that stands for itself ([95094c4](https://github.com/tom96da/re7/commit/95094c4))
- rename `es.Replacement` to `es.ReplacerArgs` ([81609f1](https://github.com/tom96da/re7/commit/81609f1))

### Fixed

- escape a surrogate written as WTF-8 in `es.Escape` ([15a0330](https://github.com/tom96da/re7/commit/15a0330))

## [0.0.7] - 2026-12-18

### Added

- document that the parts of the text in a result are subslices of the text passed in ([6b8233e](https://github.com/tom96da/re7/commit/6b8233e))

### Changed

- allocate less for `es` exec results and for replacements by a function ([d15b788](https://github.com/tom96da/re7/commit/d15b788))
- save memory in `es` replacements, global matches and splits with many results ([61b8533](https://github.com/tom96da/re7/commit/61b8533))

### Fixed

- match a lone surrogate written directly in an `es` pattern ([ffa7ee8](https://github.com/tom96da/re7/commit/ffa7ee8))

## [0.0.6] - 2026-12-17

### Changed

- remember failures only while that pays, so that long repetitions do not put it off ([aa7cc33](https://github.com/tom96da/re7/commit/aa7cc33))
- save memory in `es` string replacements on texts with many matches ([dc54190](https://github.com/tom96da/re7/commit/dc54190))

### Fixed

- report nesting past the limit as `ErrTooLarge` ([f408eab](https://github.com/tom96da/re7/commit/f408eab))
- keep searches fast on a long repetition inside or next to another one ([fb63278](https://github.com/tom96da/re7/commit/fb63278))
- compile a repetition too large to write out without writing it out first ([e772497](https://github.com/tom96da/re7/commit/e772497))

## [0.0.5] - 2026-12-15

### Added

- accept large counts of a body that matches a text in many ways ([1e20295](https://github.com/tom96da/re7/commit/1e20295))

### Changed

- search large counts by the counts that can match, so that they finish ([e4c9c60](https://github.com/tom96da/re7/commit/e4c9c60))

### Fixed

- keep a huge count with a back reference from using all memory ([7397c56](https://github.com/tom96da/re7/commit/7397c56))
- reject a repeat count whose minimum is above its maximum, however large the counts are ([77adec9](https://github.com/tom96da/re7/commit/77adec9))

## [0.0.4] - 2026-12-14

### Added

- check whether a pattern is valid without compiling it, with `Validate` ([dce1825](https://github.com/tom96da/re7/commit/dce1825))

### Changed

- keep searches and splits with `Longest` from slowing with the square of the text ([ee4c04a](https://github.com/tom96da/re7/commit/ee4c04a))
- keep ECMAScript loops that can match nothing from taking exponential time ([d0fb2b9](https://github.com/tom96da/re7/commit/d0fb2b9))

### Fixed

- find every match with `Longest`, where some were missed after a long backtrack ([afb73f7](https://github.com/tom96da/re7/commit/afb73f7))

## [0.0.3] - 2026-12-13

### Added

- accept a repetition with a count too high to write out, such as `[a-z]{5,100000000}` ([1fc026f](https://github.com/tom96da/re7/commit/1fc026f))

### Changed

- remember the failures of patterns with back references, so that most do not take exponential time ([c431590](https://github.com/tom96da/re7/commit/c431590))
- skip ahead in the DFA where a state keeps itself, as `.*.*=.*` does on long text ([11cf17f](https://github.com/tom96da/re7/commit/11cf17f))
- look for the literals of an alternation at once, which speeds up word lists by hundreds of times ([622ac4f](https://github.com/tom96da/re7/commit/622ac4f))
- fill capture groups faster, in patterns where each next character decides the path ([a149ed5](https://github.com/tom96da/re7/commit/a149ed5))
- look for literals 32 bytes at a time, in builds with GOEXPERIMENT=simd on amd64 ([b328a24](https://github.com/tom96da/re7/commit/b328a24))

### Fixed

- reject the `u` and `v` flags together in `es.Compile`, as the string flags do ([e75b303](https://github.com/tom96da/re7/commit/e75b303))
- reject the `u` and `v` flags together in a pattern made by `es.Pattern`, as `es.Compile` does ([83b9396](https://github.com/tom96da/re7/commit/83b9396))
- give the right captures in ECMAScript loops that can match nothing, after a long backtrack ([25f2a90](https://github.com/tom96da/re7/commit/25f2a90))
- stop running out of memory on a very high repeat count, such as `b{9007199254740991}` ([838357b](https://github.com/tom96da/re7/commit/838357b))

## [0.0.2] - 2026-12-11

### Added

- `Longest` makes the searches prefer the leftmost-longest match, like Go's regexp ([1a1a3be](https://github.com/tom96da/re7/commit/1a1a3be))

### Changed

- searches with ECMAScript patterns whose loops cannot match nothing can use the DFA ([40c2cb4](https://github.com/tom96da/re7/commit/40c2cb4))
- give up at once on an alternative of the pattern that the text left is too short for ([f582872](https://github.com/tom96da/re7/commit/f582872))
- hand runs of repetitions that share characters, as in `.*.*=.*`, to the DFA sooner ([411c7de](https://github.com/tom96da/re7/commit/411c7de))
- find where a match starts by reading back from a literal after a part with no bound ([931f9e5](https://github.com/tom96da/re7/commit/931f9e5))

### Fixed

- stop taking exponential time on nested loops that can match nothing, such as `((0*)*){40}$` ([b6d2129](https://github.com/tom96da/re7/commit/b6d2129))

## [0.0.1] - 2026-12-11

The first release.

### Features

- Searches 5.1 times as fast as Go's regexp, as the geometric mean over 260 benchmarks of rebar.
- One `Compile` for the syntax of Go's regexp and for the patterns of a dialect.
- The ECMAScript dialect in `es`, including the `v` flag, and an object that works as `RegExp` of JavaScript.
- Search of UTF-16 and Latin-1 text with the same compiled pattern.
- No exponential time on backtracking, except with back references.
- The functions and methods of Go's regexp, so that code that uses regexp moves to re7 with few changes.

[Unreleased]: https://github.com/tom96da/re7/compare/v0.0.9...HEAD
[0.0.9]: https://github.com/tom96da/re7/releases/tag/v0.0.9
[0.0.8]: https://github.com/tom96da/re7/releases/tag/v0.0.8
[0.0.7]: https://github.com/tom96da/re7/releases/tag/v0.0.7
[0.0.6]: https://github.com/tom96da/re7/releases/tag/v0.0.6
[0.0.5]: https://github.com/tom96da/re7/releases/tag/v0.0.5
[0.0.4]: https://github.com/tom96da/re7/releases/tag/v0.0.4
[0.0.3]: https://github.com/tom96da/re7/releases/tag/v0.0.3
[0.0.2]: https://github.com/tom96da/re7/releases/tag/v0.0.2
[0.0.1]: https://github.com/tom96da/re7/releases/tag/v0.0.1
