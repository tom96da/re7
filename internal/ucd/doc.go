// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

// Package ucd holds the Unicode data that Go's unicode package does not have.
package ucd

//go:generate go run ./gen -version 17.0.0 -tag go1.27 -out tables_17.go
//go:generate go run ./gen -version 15.0.0 -tag !go1.27 -out tables_15.go
