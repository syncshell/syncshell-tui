// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

type actionEntry struct {
	label  string
	action string
}

type actionMenu struct {
	title   string
	entries []actionEntry
	index   int
}

type confirmState struct {
	title  string
	detail string
	action string
	target string
	busy   bool
}
