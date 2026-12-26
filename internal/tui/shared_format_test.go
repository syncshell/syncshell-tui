// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestCompactCountsTruncateAtOneDecimal(t *testing.T) {
	t.Parallel()
	tests := map[int]string{
		999:       "999",
		1_033:     "1.0k",
		109_274:   "109.2k",
		999_999:   "999.9k",
		1_250_000: "1.2M",
	}
	for value, want := range tests {
		if got := formatCount(value); got != want {
			t.Errorf("formatCount(%d) = %q, want %q", value, got, want)
		}
	}
}

func TestVisualPrimitivesKeepCellGeometry(t *testing.T) {
	t.Parallel()
	if value := fitCell("界abc", 4); ansi.StringWidth(value) != 4 {
		t.Fatalf("fitCell width = %d for %q", ansi.StringWidth(value), value)
	}
	if value := centerCell("sync", 10); ansi.StringWidth(value) != 10 {
		t.Fatalf("centerCell width = %d for %q", ansi.StringWidth(value), value)
	}
	layout := computeLayout(120, 40, true)
	model := New(context.Background(), &fakeClient{}, Options{})
	content := joinPanes(model.styles, "left", "right", layout)
	lines := strings.Split(content, "\n")
	if len(lines) != layout.bodyHeight {
		t.Fatalf("pane height = %d", len(lines))
	}
	for index, line := range lines {
		if width := ansi.StringWidth(line); width != layout.width {
			t.Fatalf("line %d width = %d", index, width)
		}
	}
}
