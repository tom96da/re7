# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- `Longest` makes the searches prefer the leftmost-longest match, like Go's regexp ([1a1a3be](https://github.com/tom96da/re7/commit/1a1a3be))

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

[unreleased]: https://github.com/tom96da/re7/compare/v0.0.1...HEAD
[0.0.1]: https://github.com/tom96da/re7/releases/tag/v0.0.1
