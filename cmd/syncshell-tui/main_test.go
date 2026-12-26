// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"context"
	"io"
	"strings"
	"testing"
)

// A wrong option is refused before anything looks for Syncthing.
func TestRunRejectsUnknownValues(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]string{
		"-icons=emoji":     "invalid icon profile",
		"-theme=missing":   "unknown TUI theme",
		"-color=sometimes": "invalid color mode",
	} {
		err := run(context.Background(), []string{value}, strings.NewReader(""), io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", value, err, want)
		}
	}
}
