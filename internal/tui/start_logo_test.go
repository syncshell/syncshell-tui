// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// Each row is centered on its own, so rows of different widths shift apart.
func TestStartLogoRowsAreEquallyWide(t *testing.T) {
	t.Parallel()
	for index, row := range startLogo {
		if got, want := ansi.StringWidth(row), ansi.StringWidth(startLogo[0]); got != want {
			t.Errorf("row %d is %d cells wide, row 0 is %d", index, got, want)
		}
	}
}
