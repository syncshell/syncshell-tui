// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

type ignoredItem struct {
	kind        string
	deviceID    string
	folderID    string
	label       string
	description string
}

type ignoredState struct {
	items     []ignoredItem
	selected  int
	loading   bool
	requestID int64
	err       error
}

type ignoredMsg struct {
	generation int64
	requestID  int64
	entries    syncthing.IgnoredEntries
	err        error
}

type unignoredMsg struct {
	generation int64
	requestID  int64
	err        error
}

func (m Model) openIgnored() (Model, tea.Cmd) {
	m.beginViewContext()
	m.task = &ignoredState{loading: true, requestID: 1}
	return m, m.loadIgnoredCmd()
}

func (m Model) loadIgnoredCmd() tea.Cmd {
	requestID := m.ignored().requestID
	viewCtx := m.currentViewContext()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(viewCtx, 20*time.Second)
		defer cancel()
		entries, err := m.client.IgnoredEntries(ctx)
		return ignoredMsg{m.generation, requestID, entries, err}
	}
}

func (m Model) updateIgnored(msg ignoredMsg) (Model, tea.Cmd) {
	if m.ignored() == nil || msg.generation != m.generation ||
		msg.requestID != m.ignored().requestID {
		return m, nil
	}
	m.ignored().loading = false
	m.ignored().err = msg.err
	if msg.err != nil {
		return m, nil
	}
	var items []ignoredItem
	for _, device := range msg.entries.Devices {
		items = append(items, ignoredItem{
			kind: "device", deviceID: device.DeviceID,
			label:       cmp.Or(device.Name, shortID(device.DeviceID)),
			description: device.Address,
		})
	}
	for _, folder := range msg.entries.Folders {
		items = append(items, ignoredItem{
			kind: "folder", deviceID: folder.DeviceID, folderID: folder.ID,
			label:       cmp.Or(folder.Label, folder.ID),
			description: folder.DeviceName,
		})
	}
	slices.SortFunc(items, func(left, right ignoredItem) int {
		return cmp.Or(cmp.Compare(left.kind, right.kind), cmp.Compare(left.label, right.label))
	})
	m.ignored().items = items
	if m.ignored().selected >= len(items) {
		m.ignored().selected = max(0, len(items)-1)
	}
	return m, nil
}

func (m Model) updateIgnoredKey(message tea.KeyPressMsg) (Model, tea.Cmd) {
	switch message.String() {
	case "esc":
		m.closeViewContext()
		m.task = nil
	case "up", "k":
		m.ignored().selected = wrapIndex(m.ignored().selected-1, len(m.ignored().items))
	case "down", "j":
		m.ignored().selected = wrapIndex(m.ignored().selected+1, len(m.ignored().items))
	case "u", "enter":
		if !m.ignored().loading && len(m.ignored().items) > 0 {
			return m.unignoreSelected()
		}
	case "r":
		if !m.ignored().loading {
			m.ignored().loading = true
			m.ignored().requestID++
			return m, m.loadIgnoredCmd()
		}
	}
	return m, nil
}

func (m Model) unignoreSelected() (Model, tea.Cmd) {
	item := m.ignored().items[m.ignored().selected]
	m.ignored().loading = true
	m.ignored().requestID++
	requestID := m.ignored().requestID
	viewCtx := m.currentViewContext()
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(viewCtx, 20*time.Second)
		defer cancel()
		var err error
		if item.kind == "device" {
			err = m.client.UnignoreDevice(ctx, item.deviceID)
		} else {
			err = m.client.UnignoreFolder(ctx, item.deviceID, item.folderID)
		}
		return unignoredMsg{m.generation, requestID, err}
	}
}

func (m Model) updateUnignored(msg unignoredMsg) (Model, tea.Cmd) {
	if m.ignored() == nil || msg.generation != m.generation ||
		msg.requestID != m.ignored().requestID {
		return m, nil
	}
	if msg.err != nil {
		m.ignored().loading = false
		m.ignored().err = msg.err
		return m, nil
	}
	return m, m.loadIgnoredCmd()
}

func (m Model) ignoredView() string {
	lines := []string{m.styles.selected.Render("Ignored devices and folders"), ""}
	if m.ignored().loading {
		lines = append(lines, "Loading ignored entries...")
	} else if m.ignored().err != nil {
		lines = append(lines, m.styles.danger.Render(sanitize(m.ignored().err.Error())))
	} else if len(m.ignored().items) == 0 {
		lines = append(lines, "No ignored devices or folder offers")
	} else {
		visible, start := visibleSlice(m.ignored().items, m.ignored().selected, max(3, m.height-10))
		if start > 0 {
			lines = append(lines, m.styles.muted.Render("  ..."))
		}
		for index, item := range visible {
			index += start
			marker := "  "
			if index == m.ignored().selected {
				marker = "> "
			}
			line := fmt.Sprintf("%s%-8s %-28s %s", marker, item.kind,
				truncate(sanitize(item.label), 28), sanitize(item.description))
			if index == m.ignored().selected {
				line = m.styles.selected.Render(line)
			}
			lines = append(lines, line)
		}
		if start+len(visible) < len(m.ignored().items) {
			lines = append(lines, m.styles.muted.Render("  ..."))
		}
	}
	return strings.Join(append(lines, "", m.styles.muted.Render(
		"j/k select  u or Enter stop ignoring  r refresh  Esc close")), "\n")
}
