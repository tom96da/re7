// Copyright (c) 2026 tom96da
// SPDX-License-Identifier: MIT OR Apache-2.0

package es

import "github.com/tom96da/re7"

type (
	Hooks[S byte | uint16] = re7.Hooks[S]
	Hook[S byte | uint16]  = re7.Hook[S]
	AnyHook                = re7.AnyHook
)
