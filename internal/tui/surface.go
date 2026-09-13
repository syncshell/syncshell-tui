// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

type taskSurfaceKind uint8

const (
	surfaceNone taskSurfaceKind = iota
	surfaceMenu
	surfaceEditor
	surfaceConfirm
	surfaceItems
	surfaceVersions
	surfaceViewer
	surfaceSupport
	surfaceIgnored
	surfaceHelp
)

func (m *Model) setTaskSurface(kind taskSurfaceKind) {
	m.clearTaskSurface()
	m.surface = kind
}

func (m *Model) closeTaskSurface(kind taskSurfaceKind) {
	if m.surface != kind {
		return
	}
	m.clearTaskSurface()
	m.surface = surfaceNone
}

func (m *Model) clearTaskSurface() {
	m.menu = nil
	m.editor = nil
	m.confirm = nil
	m.items = nil
	m.versions = nil
	m.viewer = nil
	m.support = nil
	m.ignored = nil
}
