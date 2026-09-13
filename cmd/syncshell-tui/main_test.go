// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestRunRejectsUnknownIconProfileBeforeDiscovery(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	err := run(context.Background(), []string{"-icons", "emoji"},
		strings.NewReader(""), &output, &output)
	if err == nil || !strings.Contains(err.Error(), "invalid icon profile") {
		t.Fatalf("run error = %v", err)
	}
}

func TestRunRejectsUnknownThemeBeforeDiscovery(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	err := run(context.Background(), []string{"-theme", "missing-theme"},
		strings.NewReader(""), &output, &output)
	if err == nil || !strings.Contains(err.Error(), "unknown TUI theme") {
		t.Fatalf("run error = %v", err)
	}
}

func TestRunRejectsUnknownColorModeBeforeDiscovery(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	err := run(context.Background(), []string{"-color", "sometimes"},
		strings.NewReader(""), &output, &output)
	if err == nil || !strings.Contains(err.Error(), "invalid color mode") {
		t.Fatalf("run error = %v", err)
	}
}
