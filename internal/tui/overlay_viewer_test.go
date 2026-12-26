// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"strings"
	"testing"
)

func TestAboutAndIdentificationSurfaces(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.snapshot.Version.Version = "v2.1.0"
	model, command := model.openViewer(viewerAbout, "")
	message := command().(viewerMsg)
	if !strings.Contains(message.content, "Syncshell TUI") ||
		!strings.Contains(message.content, "v2.1.0") {
		t.Fatalf("about content = %q", message.content)
	}
	model, _ = model.updateViewer(message)
	model, command = model.updateViewerKey(keyPress('l'))
	message = command().(viewerMsg)
	if !strings.Contains(message.content, "License") {
		t.Fatalf("license content = %q", message.content)
	}

	model, _ = model.openViewer(viewerIdentification, "DEVICE-ID")
	message = model.loadViewerCmd()().(viewerMsg)
	if !strings.Contains(message.content, "DEVICE-ID") {
		t.Fatalf("identification content = %q", message.content)
	}
}
