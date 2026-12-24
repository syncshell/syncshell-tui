// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

type versionFile struct {
	path     string
	versions []syncthing.FileVersion
}

type versionsState struct {
	folderID  string
	filter    textinput.Model
	fromInput textinput.Model
	toInput   textinput.Model
	inputMode string
	from      time.Time
	to        time.Time
	files     []versionFile
	selection syncthing.RestoreSelection
	selected  int
	loading   bool
	restoring bool
	confirm   bool
	requestID int64
	failures  syncthing.RestoreFailures
	err       error
}

type versionsMsg struct {
	generation int64
	requestID  int64
	versions   syncthing.Versions
	err        error
}

type versionsRestoredMsg struct {
	generation int64
	requestID  int64
	failures   syncthing.RestoreFailures
	err        error
	// fresh is the folder's versions when a pick was gone; nothing was
	// restored then.
	fresh syncthing.Versions
}

func (m Model) openVersions() (Model, tea.Cmd) {
	folder, ok := m.selectedFolder()
	if !ok {
		return m, nil
	}
	m.beginViewContext()
	filter := textinput.New()
	filter.Prompt = ""
	filter.Placeholder = "path"
	fromInput := textinput.New()
	fromInput.Prompt = ""
	fromInput.Placeholder = "YYYY-MM-DD"
	// Without a width the placeholder shows only its first letter.
	fromInput.SetWidth(len(fromInput.Placeholder))
	toInput := textinput.New()
	toInput.Prompt = ""
	toInput.Placeholder = "YYYY-MM-DD"
	toInput.SetWidth(len(toInput.Placeholder))
	m.task = &versionsState{
		folderID: folder.ID, filter: filter, fromInput: fromInput, toInput: toInput,
		selection: make(syncthing.RestoreSelection),
		loading:   true, requestID: 1,
	}
	return m, m.loadVersionsCmd()
}

func (m Model) loadVersionsCmd() tea.Cmd {
	state := *m.versions()
	ctx := m.currentViewContext()
	return func() tea.Msg {
		versions, err := m.client.Versions(ctx, state.folderID)
		return versionsMsg{m.generation, state.requestID, versions, err}
	}
}

func (m Model) updateVersions(msg versionsMsg) (Model, tea.Cmd) {
	if m.versions() == nil || msg.generation != m.generation ||
		msg.requestID != m.versions().requestID {
		return m, nil
	}
	m.versions().loading = false
	m.versions().err = msg.err
	if msg.err != nil {
		return m, nil
	}
	m.applyVersions(msg.versions)
	return m, nil
}

// applyVersions shows the folder's current versions. Picks of versions that
// are gone are dropped, and the cursor stays inside the list.
func (m *Model) applyVersions(versions syncthing.Versions) {
	state := m.versions()
	state.files = make([]versionFile, 0, len(versions))
	for path, fileVersions := range versions {
		slices.SortFunc(fileVersions, func(left, right syncthing.FileVersion) int {
			return right.VersionTime.Compare(left.VersionTime)
		})
		state.files = append(state.files, versionFile{path: path, versions: fileVersions})
	}
	slices.SortFunc(state.files, func(left, right versionFile) int {
		return cmp.Compare(left.path, right.path)
	})
	for path, picked := range state.selection {
		if !versionExists(versions, path, picked) {
			delete(state.selection, path)
		}
	}
	state.selected = max(0, min(state.selected, len(m.filteredVersionFiles())-1))
}

func versionExists(versions syncthing.Versions, path string, at time.Time) bool {
	return slices.ContainsFunc(versions[path], func(version syncthing.FileVersion) bool {
		return version.VersionTime.Equal(at)
	})
}

func (m Model) updateVersionsKey(message tea.KeyPressMsg) (Model, tea.Cmd) {
	state := m.versions()
	if state.confirm {
		switch message.String() {
		case "y", "Y":
			return m.restoreSelectedVersions()
		case "n", "N", "esc":
			state.confirm = false
		}
		return m, nil
	}
	if state.inputMode != "" {
		return m.updateVersionInput(message)
	}
	// While a restore runs, a reload would drop its result, a new selection
	// would be cleared as restored, and esc would cancel it halfway.
	if state.restoring {
		switch message.String() {
		case "up", "k", "down", "j":
		default:
			m.feedback = footerNote{text: "Restoring: wait for the result", role: roleWarning}
			return m, nil
		}
	}
	switch message.String() {
	case "esc":
		m.closeViewContext()
		m.task = nil
	case "/":
		state.inputMode = "path"
		return m, state.filter.Focus()
	case "f":
		state.inputMode = "from"
		return m, state.fromInput.Focus()
	case "t":
		state.inputMode = "to"
		return m, state.toInput.Focus()
	case "up", "k":
		state.selected = wrapIndex(state.selected-1, len(m.filteredVersionFiles()))
	case "down", "j":
		state.selected = wrapIndex(state.selected+1, len(m.filteredVersionFiles()))
	case "left", "h":
		m.cycleVersion(-1)
	case "right", "l", "space":
		m.cycleVersion(1)
	case "N":
		m.selectVersionSet("newest")
	case "O":
		m.selectVersionSet("oldest")
	case "X":
		m.selectVersionSet("none")
	case "enter":
		if len(state.selection) > 0 && !state.loading && !state.restoring {
			state.confirm = true
		}
	case "r":
		if !state.loading {
			state.loading = true
			state.requestID++
			return m, m.loadVersionsCmd()
		}
	}
	return m, nil
}

func (m Model) updateVersionInput(message tea.KeyPressMsg) (Model, tea.Cmd) {
	state := m.versions()
	switch message.String() {
	case "esc":
		m.blurVersionInput()
		return m, nil
	case "enter":
		if err := m.applyVersionDateInput(); err != nil {
			state.err = err
			return m, nil
		}
		m.blurVersionInput()
		state.selected = 0
		return m, nil
	}
	var command tea.Cmd
	switch state.inputMode {
	case "path":
		state.filter, command = state.filter.Update(message)
	case "from":
		state.fromInput, command = state.fromInput.Update(message)
	case "to":
		state.toInput, command = state.toInput.Update(message)
	}
	state.selected = 0
	state.err = nil
	return m, command
}

func (m Model) filteredVersionFiles() []versionFile {
	query := strings.ToLower(strings.TrimSpace(m.versions().filter.Value()))
	if query == "" && m.versions().from.IsZero() && m.versions().to.IsZero() {
		return m.versions().files
	}
	var result []versionFile
	for _, file := range m.versions().files {
		if !strings.Contains(strings.ToLower(file.path), query) {
			continue
		}
		filtered := versionFile{path: file.path}
		for _, version := range file.versions {
			if !m.versions().from.IsZero() && version.VersionTime.Before(m.versions().from) {
				continue
			}
			if !m.versions().to.IsZero() && version.VersionTime.After(m.versions().to) {
				continue
			}
			filtered.versions = append(filtered.versions, version)
		}
		if len(filtered.versions) > 0 {
			result = append(result, filtered)
		}
	}
	return result
}

func (m *Model) blurVersionInput() {
	m.versions().filter.Blur()
	m.versions().fromInput.Blur()
	m.versions().toInput.Blur()
	m.versions().inputMode = ""
}

func (m *Model) applyVersionDateInput() error {
	from, err := parseDate(m.versions().fromInput.Value(), false)
	if err != nil {
		return fmt.Errorf("from date: %w", err)
	}
	to, err := parseDate(m.versions().toInput.Value(), true)
	if err != nil {
		return fmt.Errorf("to date: %w", err)
	}
	if !from.IsZero() && !to.IsZero() && from.After(to) {
		return errors.New("from date must not be after to date")
	}
	m.versions().from, m.versions().to = from, to
	return nil
}

func parseDate(value string, endOfDay bool) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		parsed, err := time.ParseInLocation(layout, value, time.Local)
		if err == nil {
			if layout == "2006-01-02" && endOfDay {
				parsed = parsed.Add(24*time.Hour - time.Nanosecond)
			}
			return parsed, nil
		}
	}
	return time.Time{}, errors.New("use YYYY-MM-DD, local date-time, or RFC3339")
}

func (m *Model) cycleVersion(delta int) {
	files := m.filteredVersionFiles()
	if len(files) == 0 {
		return
	}
	file := files[m.versions().selected]
	current, selected := m.versions().selection[file.path]
	index := -1
	if selected {
		for candidate, version := range file.versions {
			if version.VersionTime.Equal(current) {
				index = candidate
				break
			}
		}
	}
	index = wrapIndex(index+1+delta, len(file.versions)+1) - 1
	if index < 0 {
		delete(m.versions().selection, file.path)
	} else {
		m.versions().selection[file.path] = file.versions[index].VersionTime
	}
}

// hiddenPicks lists picked files that the current filter does not show.
func (m Model) hiddenPicks() map[string]bool {
	shown := map[string]bool{}
	for _, file := range m.filteredVersionFiles() {
		shown[file.path] = true
	}
	hidden := map[string]bool{}
	for path := range m.versions().selection {
		if !shown[path] {
			hidden[path] = true
		}
	}
	return hidden
}

func (m Model) selectionCountText() string {
	text := fmt.Sprintf("Selected: %d", len(m.versions().selection))
	if hidden := len(m.hiddenPicks()); hidden > 0 {
		text += fmt.Sprintf(" (%d hidden by the filter)", hidden)
	}
	return text
}

// selectionLines names the picks, at most limit of them.
func (m Model) selectionLines(limit int) []string {
	hidden := m.hiddenPicks()
	paths := slices.Sorted(maps.Keys(m.versions().selection))
	lines := make([]string, 0, min(len(paths), limit)+1)
	for index, path := range paths {
		if index == limit {
			lines = append(lines, fmt.Sprintf("  ... and %d more", len(paths)-limit))
			break
		}
		line := "  " + sanitize(path) + "  " + m.versions().selection[path].Local().Format("2006-01-02 15:04:05")
		if hidden[path] {
			line += "  (hidden by the filter)"
		}
		lines = append(lines, line)
	}
	return lines
}

func (m *Model) selectVersionSet(mode string) {
	for _, file := range m.filteredVersionFiles() {
		if len(file.versions) == 0 || mode == "none" {
			delete(m.versions().selection, file.path)
			continue
		}
		index := 0
		if mode == "oldest" {
			index = len(file.versions) - 1
		}
		m.versions().selection[file.path] = file.versions[index].VersionTime
	}
}

func (m Model) restoreSelectedVersions() (Model, tea.Cmd) {
	state := m.versions()
	state.confirm = false
	state.restoring = true
	state.requestID++
	requestID := state.requestID
	selection := maps.Clone(state.selection)
	viewCtx := m.currentViewContext()
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(viewCtx, longOperation)
		defer cancel()
		// Restoring a version that is gone deletes the current file on every
		// device, so the picks are checked against Syncthing first.
		current, err := m.client.Versions(ctx, state.folderID)
		if err != nil {
			return versionsRestoredMsg{generation: m.generation, requestID: requestID, err: err}
		}
		var gone []string
		for path, picked := range selection {
			if !versionExists(current, path, picked) {
				gone = append(gone, path)
			}
		}
		if len(gone) > 0 {
			slices.Sort(gone)
			return versionsRestoredMsg{generation: m.generation, requestID: requestID, fresh: current,
				err: fmt.Errorf("nothing was restored: the versions of %s changed; the list shows them as they are now",
					strings.Join(gone, ", "))}
		}
		failures, err := m.client.RestoreVersions(ctx, state.folderID, selection)
		return versionsRestoredMsg{generation: m.generation, requestID: requestID, failures: failures, err: err}
	}
}

func (m Model) updateVersionsRestored(msg versionsRestoredMsg) (Model, tea.Cmd) {
	if m.versions() == nil || msg.generation != m.generation ||
		msg.requestID != m.versions().requestID {
		return m, nil
	}
	m.versions().restoring = false
	m.versions().err = msg.err
	if msg.fresh != nil {
		m.applyVersions(msg.fresh)
	}
	if msg.err != nil {
		return m, nil
	}
	if len(msg.failures) == 0 {
		m.closeViewContext()
		m.task = nil
		m.feedback = footerNote{text: "Selected versions restored", role: roleSuccess}
		return m.startHydration()
	}
	m.versions().failures = msg.failures
	for path := range m.versions().selection {
		if _, failed := msg.failures[path]; !failed {
			delete(m.versions().selection, path)
		}
	}
	return m, nil
}

func (m Model) versionsView() string {
	state := m.versions()
	filter := state.filter.View()
	if !state.filter.Focused() && state.filter.Value() == "" {
		filter = m.styles.muted.Render("press / to filter")
	}
	lines := []string{
		m.styles.selected.Render("Restore versions") + " - " + sanitize(state.folderID),
		"Filter: " + filter,
		"From: " + state.fromInput.View() + "  To: " + state.toInput.View(),
		m.selectionCountText(),
		"",
	}
	if state.confirm {
		// Every pick is named, also the ones the filter hides: they are
		// replaced as well.
		lines = append(lines, m.styles.warning.Render(fmt.Sprintf("Restore these %d versions?", len(state.selection))))
		lines = append(lines, m.selectionLines(8)...)
		lines = append(lines, "Press y to restore or n to cancel.")
		return strings.Join(lines, "\n")
	}
	if state.loading {
		lines = append(lines, "Loading versions...")
	} else if state.err != nil {
		lines = append(lines, m.styles.danger.Render(sanitize(state.err.Error())))
	} else if len(m.filteredVersionFiles()) == 0 {
		lines = append(lines, "No file versions match")
	} else {
		files := m.filteredVersionFiles()
		visible, start := visibleSlice(files, state.selected, max(3, m.height-12))
		if start > 0 {
			lines = append(lines, m.styles.muted.Render("  ..."))
		}
		for index, file := range visible {
			index += start
			marker := "  "
			if index == state.selected {
				marker = "> "
			}
			selection := "do not restore"
			if selected, ok := state.selection[file.path]; ok {
				selection = selected.Local().Format("2006-01-02 15:04:05")
			}
			line := marker + truncate(sanitize(file.path), max(20, m.width/2)) +
				"  " + selection
			if index == state.selected {
				line = m.styles.selected.Render(line)
			}
			lines = append(lines, line)
		}
		if start+len(visible) < len(files) {
			lines = append(lines, m.styles.muted.Render("  ..."))
		}
	}
	for _, path := range sortedKeys(state.failures) {
		lines = append(lines, m.styles.danger.Render(sanitize(path+": "+state.failures[path])))
	}
	status := "j/k file  h/l version  / path  f from  t to  N newest  O oldest  X none  Enter restore  Esc close"
	if state.restoring {
		status = "Restoring selected versions..."
	}
	return strings.Join(append(lines, "", m.styles.muted.Render(status)), "\n")
}
