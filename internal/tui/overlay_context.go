// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import "context"

func (m *Model) beginViewContext() {
	if m.conflicts.loading {
		m.conflicts.loading = false
		m.conflicts.requestID++
	}
	m.closeViewContext()
	m.viewCtx, m.viewCancel = context.WithCancel(m.ctx)
}

func (m *Model) closeViewContext() {
	if m.viewCancel != nil {
		m.viewCancel()
	}
	m.viewCtx = nil
	m.viewCancel = nil
}

// closeOverlay leaves the open task and stops what it still reads.
func (m *Model) closeOverlay() {
	m.closeViewContext()
	m.task = nil
}

func (m Model) currentViewContext() context.Context {
	if m.viewCtx != nil {
		return m.viewCtx
	}
	return m.ctx
}
