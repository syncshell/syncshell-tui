// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
)

type viewerState struct {
	kind          string
	title         string
	viewport      viewport.Model
	loading       bool
	requestID     int64
	err           error
	reportVersion int
	reportDiff    bool
	target        string
	page          int
}

type viewerMsg struct {
	generation int64
	requestID  int64
	content    string
	err        error
}

type supportPrompt struct {
	input     textinput.Model
	saving    bool
	requestID int64
	err       error
}

type supportSavedMsg struct {
	generation int64
	requestID  int64
	path       string
	err        error
}

func (m Model) openViewer(kind string) (Model, tea.Cmd) {
	m.beginViewContext()
	titles := map[string]string{
		"recent-changes": "Recent changes",
		"diagnostics":    "Connection diagnostics",
		"logs":           "Syncthing logs",
		"usage-report":   "Anonymous usage report",
		"about":          "About",
		"identification": "Device identification",
	}
	m.setTaskSurface(surfaceViewer)
	m.viewer = &viewerState{
		kind:      kind,
		title:     titles[kind],
		viewport:  viewport.New(viewport.WithWidth(max(20, m.width-2)), viewport.WithHeight(max(5, m.height-10))),
		loading:   true,
		requestID: 1,
	}
	if kind == "usage-report" {
		m.viewer.reportVersion = max(2, m.snapshot.System.URVersionMax)
	}
	m.viewer.viewport.SoftWrap = true
	return m, m.loadViewerCmd()
}

func (m Model) loadViewerCmd() tea.Cmd {
	state := *m.viewer
	viewCtx := m.currentViewContext()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(viewCtx, 30*time.Second)
		defer cancel()
		var content string
		var err error
		switch state.kind {
		case "recent-changes":
			var value any
			value, err = m.client.RecentChanges(ctx, 25)
			if err == nil {
				content, err = prettyJSON(value)
			}
		case "diagnostics":
			content, err = prettyJSON(map[string]any{
				"endpoint":         m.client.Endpoint(),
				"system":           m.snapshot.System,
				"version":          m.snapshot.Version,
				"connections":      m.snapshot.Connections,
				"folderStatistics": m.snapshot.FolderStats,
				"deviceStatistics": m.snapshot.DeviceStats,
				"restartRequired":  m.snapshot.RestartRequired,
			})
		case "logs":
			response, readErr := m.client.Logs(ctx, time.Time{})
			err = readErr
			if err == nil {
				var lines []string
				for _, entry := range response.Messages {
					lines = append(lines, fmt.Sprintf("%s %-5s %s",
						entry.When.Local().Format("2006-01-02 15:04:05"),
						entry.Level, sanitize(entry.Message)))
				}
				content = strings.Join(lines, "\n")
			}
		case "usage-report":
			var report json.RawMessage
			report, err = m.client.UsageReport(ctx, state.reportVersion)
			if err == nil && state.reportDiff && state.reportVersion > 2 {
				var previous json.RawMessage
				previous, err = m.client.UsageReport(ctx, state.reportVersion-1)
				if err == nil {
					report, err = usageReportDiff(report, previous)
				}
			}
			if err == nil {
				var output bytes.Buffer
				if indentErr := json.Indent(&output, report, "", "  "); indentErr != nil {
					err = indentErr
				} else {
					content = output.String()
				}
			}
		case "about":
			pages := []string{
				"Syncshell TUI\n\nOne Syncthing, every interface.\n\n" +
					"Syncthing " + sanitize(m.snapshot.Version.Version) + "\n" +
					"https://syncthing.net/\nhttps://github.com/omarchy-QOL/syncshell-tui",
				"License\n\nSyncshell TUI is licensed under MPL-2.0.\n\n" +
					"Syncthing is distributed under MPL-2.0.",
			}
			content = pages[wrapIndex(state.page, len(pages))]
		case "identification":
			content = "Device ID\n\n" + sanitize(state.target) +
				"\n\nTerminal QR output is intentionally not bundled; use the full ID above."
		}
		return viewerMsg{m.generation, state.requestID, content, err}
	}
}

func (m Model) updateViewer(msg viewerMsg) (Model, tea.Cmd) {
	if m.viewer == nil || msg.generation != m.generation ||
		msg.requestID != m.viewer.requestID {
		return m, nil
	}
	m.viewer.loading = false
	m.viewer.err = msg.err
	if msg.err == nil {
		offset := m.viewer.viewport.YOffset()
		m.viewer.viewport.SetContent(msg.content)
		m.viewer.viewport.SetYOffset(offset)
	}
	return m, nil
}

func (m Model) updateViewerKey(message tea.KeyPressMsg) (Model, tea.Cmd) {
	switch message.String() {
	case "esc":
		m.closeViewContext()
		m.closeTaskSurface(surfaceViewer)
		return m, nil
	case "r":
		if !m.viewer.loading {
			m.viewer.loading = true
			m.viewer.requestID++
			return m, m.loadViewerCmd()
		}
		return m, nil
	case "left", "h":
		if m.viewer.kind == "usage-report" && m.viewer.reportVersion > 2 && !m.viewer.loading {
			m.viewer.reportVersion--
			return m.reloadViewer()
		}
		if m.viewer.kind == "about" {
			m.viewer.page = wrapIndex(m.viewer.page-1, 2)
			return m.reloadViewer()
		}
	case "right", "l":
		maximum := max(2, m.snapshot.System.URVersionMax)
		if m.viewer.kind == "usage-report" && m.viewer.reportVersion < maximum && !m.viewer.loading {
			m.viewer.reportVersion++
			return m.reloadViewer()
		}
		if m.viewer.kind == "about" {
			m.viewer.page = wrapIndex(m.viewer.page+1, 2)
			return m.reloadViewer()
		}
	case "d":
		if m.viewer.kind == "usage-report" && m.viewer.reportVersion > 2 && !m.viewer.loading {
			m.viewer.reportDiff = !m.viewer.reportDiff
			return m.reloadViewer()
		}
	}
	var command tea.Cmd
	m.viewer.viewport, command = m.viewer.viewport.Update(message)
	return m, command
}

func (m Model) reloadViewer() (Model, tea.Cmd) {
	m.viewer.loading = true
	m.viewer.requestID++
	return m, m.loadViewerCmd()
}

func (m *Model) resizeViewer() {
	if m.viewer == nil {
		return
	}
	m.viewer.viewport.SetWidth(max(20, m.width-2))
	m.viewer.viewport.SetHeight(max(5, m.height-10))
}

func (m Model) viewerView() string {
	title := m.viewer.title
	if m.viewer.kind == "usage-report" {
		title += fmt.Sprintf(" v%d", m.viewer.reportVersion)
		if m.viewer.reportDiff {
			title += " changes only"
		}
	}
	if m.viewer.kind == "about" {
		pages := []string{"General", "License"}
		title += " · " + pages[wrapIndex(m.viewer.page, len(pages))]
	}
	lines := []string{selectedStyle.Render(title), ""}
	if m.viewer.loading {
		lines = append(lines, "Loading...")
	} else if m.viewer.err != nil {
		lines = append(lines, errorStyle.Render(sanitize(m.viewer.err.Error())))
	} else {
		lines = append(lines, m.viewer.viewport.View())
	}
	help := "j/k scroll  PgUp/PgDn page  r refresh  Esc close"
	if m.viewer.kind == "usage-report" {
		help = "j/k scroll  h/l report version  d changes only  r refresh  Esc close"
	}
	if m.viewer.kind == "about" {
		help = "h/l tabs  j/k scroll  Esc close"
	}
	lines = append(lines, "", dimStyle.Render(help))
	return strings.Join(lines, "\n")
}

func (m Model) openSupportPrompt() (Model, tea.Cmd) {
	m.beginViewContext()
	input := textinput.New()
	input.Prompt = "Path: "
	input.SetValue("syncshell-support-" + time.Now().Format("20060102-150405") + ".zip")
	m.setTaskSurface(surfaceSupport)
	m.support = &supportPrompt{input: input, requestID: 1}
	return m, input.Focus()
}

func (m Model) updateSupportKey(message tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.support.saving {
		return m, nil
	}
	switch message.String() {
	case "esc":
		m.closeViewContext()
		m.closeTaskSurface(surfaceSupport)
		return m, nil
	case "enter":
		path := strings.TrimSpace(m.support.input.Value())
		if path == "" {
			m.support.err = fmt.Errorf("output path is required")
			return m, nil
		}
		m.support.saving = true
		m.support.requestID++
		requestID := m.support.requestID
		viewCtx := m.currentViewContext()
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(viewCtx, 2*time.Minute)
			defer cancel()
			err := m.client.SaveSupportBundle(ctx, path)
			return supportSavedMsg{m.generation, requestID, path, err}
		}
	}
	var command tea.Cmd
	m.support.input, command = m.support.input.Update(message)
	m.support.err = nil
	return m, command
}

func (m Model) updateSupportSaved(msg supportSavedMsg) (Model, tea.Cmd) {
	if m.support == nil || msg.generation != m.generation ||
		msg.requestID != m.support.requestID {
		return m, nil
	}
	m.support.saving = false
	if msg.err != nil {
		m.support.err = msg.err
		return m, nil
	}
	m.closeTaskSurface(surfaceSupport)
	m.closeViewContext()
	m.feedback = "Support bundle saved to " + msg.path
	return m, nil
}

func (m Model) supportView() string {
	lines := []string{
		selectedStyle.Render("Save support bundle"),
		"",
		"The bundle may contain sensitive diagnostics. It is saved privately and never uploaded.",
		"",
		m.support.input.View(),
	}
	if m.support.err != nil {
		lines = append(lines, "", errorStyle.Render(sanitize(m.support.err.Error())))
	}
	status := "Enter save  Esc cancel"
	if m.support.saving {
		status = "Saving support bundle..."
	}
	return strings.Join(append(lines, "", dimStyle.Render(status)), "\n")
}

func prettyJSON(value any) (string, error) {
	document, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	var output bytes.Buffer
	if err := json.Indent(&output, document, "", "  "); err != nil {
		return "", err
	}
	return output.String(), nil
}

func usageReportDiff(current, previous json.RawMessage) (json.RawMessage, error) {
	var currentValues, previousValues map[string]any
	if err := json.Unmarshal(current, &currentValues); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(previous, &previousValues); err != nil {
		return nil, err
	}
	for key := range currentValues {
		if _, existed := previousValues[key]; existed {
			delete(currentValues, key)
		}
	}
	return json.Marshal(currentValues)
}
