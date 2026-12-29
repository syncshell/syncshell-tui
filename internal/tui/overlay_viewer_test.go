// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"strings"
	"testing"
)

func TestAboutAndIdentificationSurfaces(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{Version: "0.1.6"})
	model.loading = false
	model.snapshot.Version.Version = "v2.1.0"
	model, command := model.openViewer(viewerAbout, "")
	message := command().(viewerMsg)
	if !strings.Contains(message.content, "Syncshell TUI 0.1.6") ||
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
