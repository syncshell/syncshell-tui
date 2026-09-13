// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"testing"
)

func TestTaskSurfaceHasOneActivePayload(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model, _ = model.openViewer("logs")
	if model.surface != surfaceViewer || model.viewer == nil {
		t.Fatal("viewer surface was not opened")
	}
	model = model.openGlobalMenu()
	if model.surface != surfaceMenu || model.menu == nil || model.viewer != nil {
		t.Fatalf("menu surface retained another payload: %#v", model)
	}
	model, _ = model.openSettingsEditor("General")
	if model.surface != surfaceEditor || model.editor == nil || model.menu != nil {
		t.Fatalf("editor surface retained another payload: %#v", model)
	}
	model.closeTaskSurface(surfaceEditor)
	if model.hasTaskSurface() || model.editor != nil {
		t.Fatal("task surface did not close")
	}
}
