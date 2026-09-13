// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
)

const secretPlaceholder = "[unchanged]"

type editorState struct {
	title          string
	resourceKind   syncthing.ResourceKind
	section        syncthing.ConfigSection
	id             string
	add            bool
	form           *formState
	baseline       json.RawMessage
	loading        bool
	saving         bool
	discardConfirm bool
	requestID      int64
	err            error
	hints          []string
	prefill        map[string]any
	shareDeviceID  string
	ignoreFolderID string
	logLevels      bool
	settings       bool
	advanced       bool
	initialTab     string
	ignoreBaseline []string
	includeIgnores bool
	configBaseline json.RawMessage
}

func (m Model) openLogLevelEditor() (Model, tea.Cmd) {
	m.beginViewContext()
	m.setTaskSurface(surfaceEditor)
	m.editor = newEditor("Edit logging levels")
	m.editor.logLevels = true
	m.resizeEditor()
	return m, m.loadEditorCmd()
}

func (m Model) openSettingsEditor(tab string) (Model, tea.Cmd) {
	m.beginViewContext()
	m.setTaskSurface(surfaceEditor)
	m.editor = newEditor("Settings")
	m.editor.settings = true
	m.editor.initialTab = tab
	m.resizeEditor()
	return m, m.loadEditorCmd()
}

func (m Model) openAdvancedEditor() (Model, tea.Cmd) {
	m.beginViewContext()
	m.setTaskSurface(surfaceEditor)
	m.editor = newEditor("Advanced Configuration")
	m.editor.advanced = true
	m.resizeEditor()
	return m, m.loadEditorCmd()
}

func (e editorState) fullConfig() bool {
	return e.settings || e.advanced
}

func (m Model) openIgnoreEditor(folderID string) (Model, tea.Cmd) {
	m.beginViewContext()
	m.setTaskSurface(surfaceEditor)
	m.editor = newEditor("Edit ignore patterns")
	m.editor.ignoreFolderID = folderID
	m.resizeEditor()
	return m, m.loadEditorCmd()
}

func (m Model) openShareEditor(folderID, deviceID string) (Model, tea.Cmd) {
	updated, command := m.openResourceEditor(syncthing.ResourceFolder, folderID, false)
	updated.editor.shareDeviceID = deviceID
	return updated, command
}

func (m Model) openPrefilledResourceEditor(
	kind syncthing.ResourceKind,
	prefill map[string]any,
) (Model, tea.Cmd) {
	updated, command := m.openResourceEditor(kind, "", true)
	updated.editor.prefill = prefill
	return updated, command
}

type editorLoadedMsg struct {
	generation     int64
	requestID      int64
	document       json.RawMessage
	err            error
	hints          []string
	ignorePatterns []string
	includeIgnores bool
	themes         []string
	configDocument json.RawMessage
}

type editorSavedMsg struct {
	generation int64
	requestID  int64
	identity   string
	err        error
	stale      bool
	reconnect  bool
}

func (m Model) openResourceEditor(
	kind syncthing.ResourceKind,
	id string,
	add bool,
) (Model, tea.Cmd) {
	m.beginViewContext()
	m.setTaskSurface(surfaceEditor)
	title := "Edit " + string(kind)
	if add {
		title = "Add " + string(kind)
	}
	m.editor = newEditor(title)
	m.editor.resourceKind = kind
	m.editor.id = id
	m.editor.add = add
	m.resizeEditor()
	return m, m.loadEditorCmd()
}

func (m Model) openSectionEditor(section syncthing.ConfigSection) (Model, tea.Cmd) {
	m.beginViewContext()
	m.setTaskSurface(surfaceEditor)
	m.editor = newEditor("Edit " + strings.ReplaceAll(string(section), "/", " "))
	m.editor.section = section
	m.resizeEditor()
	return m, m.loadEditorCmd()
}

func newEditor(title string) *editorState {
	return &editorState{title: title, loading: true, requestID: 1}
}

func (m Model) loadEditorCmd() tea.Cmd {
	editor := *m.editor
	viewCtx := m.currentViewContext()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(viewCtx, 20*time.Second)
		defer cancel()
		var document json.RawMessage
		var hints []string
		var themes []string
		var err error
		if editor.fullConfig() {
			document, err = m.client.ConfigDocument(ctx)
			if err == nil {
				var themeErr error
				themes, themeErr = m.client.Themes(ctx)
				if themeErr == nil && len(themes) > 0 {
					hints = append(hints, "available GUI themes: "+strings.Join(themes, ", "))
				}
			}
		} else if editor.logLevels {
			var facilities syncthing.LogFacilities
			facilities, err = m.client.LogFacilities(ctx)
			if err == nil {
				document, err = json.Marshal(facilities.Levels)
			}
		} else if editor.ignoreFolderID != "" {
			var patterns syncthing.IgnorePatterns
			patterns, err = m.client.IgnorePatterns(ctx, editor.ignoreFolderID)
			if err == nil {
				document, err = json.Marshal(patterns)
			}
		} else if editor.section != "" {
			document, err = m.client.Section(ctx, editor.section)
			if err == nil && editor.section == syncthing.SectionGUI {
				themes, _ := m.client.Themes(ctx)
				if len(themes) > 0 {
					hints = append(hints,
						"available GUI themes: "+strings.Join(themes, ", "))
				}
				if m.snapshot.System.GUIAddressOverridden {
					hints = append(hints,
						"GUI address is overridden by daemon startup options")
				}
			}
		} else if editor.add {
			document, err = m.client.DefaultResource(ctx, editor.resourceKind)
			if err == nil && editor.resourceKind == syncthing.ResourceFolder {
				var id string
				id, err = m.client.RandomString(ctx, 10)
				if err == nil {
					document, err = setJSONIdentity(document, "id", id)
				}
			}
		} else {
			document, err = m.client.Resource(ctx, editor.resourceKind, editor.id)
		}
		var configDocument json.RawMessage
		if err == nil && editor.resourceKind == syncthing.ResourceDevice {
			configDocument, err = m.client.ConfigDocument(ctx)
		}
		if err == nil {
			ignorePatterns, includeIgnores, ignoreErr := m.loadEditorIgnores(ctx, editor, document)
			if ignoreErr != nil {
				hints = append(hints, "ignore patterns unavailable: "+ignoreErr.Error())
			} else {
				return editorLoadedMsg{
					generation: m.generation, requestID: editor.requestID,
					document: document, hints: hints,
					ignorePatterns: ignorePatterns, includeIgnores: includeIgnores,
					themes: themes, configDocument: configDocument,
				}
			}
		}
		return editorLoadedMsg{
			generation:     m.generation,
			requestID:      editor.requestID,
			document:       document,
			err:            err,
			hints:          hints,
			themes:         themes,
			configDocument: configDocument,
		}
	}
}

func (m Model) loadEditorIgnores(
	ctx context.Context,
	editor editorState,
	document json.RawMessage,
) ([]string, bool, error) {
	if editor.resourceKind != syncthing.ResourceFolder &&
		editor.section != syncthing.SectionDefaultFolder {
		return nil, false, nil
	}
	if editor.section == syncthing.SectionDefaultFolder || editor.add {
		defaults, err := m.client.Section(ctx, syncthing.SectionDefaultIgnores)
		if err != nil {
			return nil, false, err
		}
		var patterns struct {
			Lines []string `json:"lines"`
		}
		if err := json.Unmarshal(defaults, &patterns); err != nil {
			return nil, false, err
		}
		return patterns.Lines, true, nil
	}
	var folder struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(document, &folder); err != nil {
		return nil, false, err
	}
	if folder.Type == "receiveencrypted" {
		return nil, false, nil
	}
	patterns, err := m.client.IgnorePatterns(ctx, editor.id)
	return patterns.Ignore, err == nil, err
}

func (m Model) updateEditorLoaded(msg editorLoadedMsg) (Model, tea.Cmd) {
	if m.editor == nil || msg.generation != m.generation ||
		msg.requestID != m.editor.requestID {
		return m, nil
	}
	m.editor.loading = false
	if msg.err != nil {
		m.editor.err = msg.err
		return m, nil
	}
	if len(m.editor.prefill) > 0 {
		var object map[string]any
		if err := json.Unmarshal(msg.document, &object); err != nil {
			m.editor.err = errors.New("syncthing returned invalid default configuration")
			return m, nil
		}
		for key, value := range m.editor.prefill {
			object[key] = value
		}
		var err error
		msg.document, err = json.Marshal(object)
		if err != nil {
			m.editor.err = errors.New("could not prepare offered configuration")
			return m, nil
		}
	}
	if m.editor.resourceKind == syncthing.ResourceFolder &&
		(m.editor.add || m.editor.shareDeviceID != "") {
		var object map[string]any
		if err := json.Unmarshal(msg.document, &object); err != nil {
			m.editor.err = errors.New("syncthing returned invalid folder configuration")
			return m, nil
		}
		deviceIDs := []string{m.editor.shareDeviceID}
		if m.editor.add {
			deviceIDs = append(deviceIDs, m.snapshot.System.MyID)
		}
		for _, deviceID := range deviceIDs {
			if deviceID != "" {
				appendFolderMember(object, deviceID)
			}
		}
		var err error
		msg.document, err = json.Marshal(object)
		if err != nil {
			m.editor.err = errors.New("could not prepare folder sharing")
			return m, nil
		}
	}
	var err error
	{
		var config map[string]any
		if len(msg.configDocument) > 0 {
			masked, maskErr := transformSecrets(msg.configDocument, nil)
			if maskErr != nil || json.Unmarshal(masked, &config) != nil {
				m.editor.err = errors.New("syncthing returned invalid configuration")
				return m, nil
			}
		}
		m.editor.form, err = newDocumentFormWithContext(*m.editor, msg.document,
			formContext{
				myID:           m.snapshot.System.MyID,
				devices:        m.snapshot.Config.Devices,
				ignorePatterns: msg.ignorePatterns,
				includeIgnores: msg.includeIgnores,
				themes:         msg.themes,
				config:         config,
			})
		if err != nil {
			m.editor.err = err
			return m, nil
		}
		m.editor.form.selectTab(m.editor.initialTab)
	}
	m.editor.baseline = append(json.RawMessage(nil), msg.document...)
	m.editor.ignoreBaseline = append([]string(nil), msg.ignorePatterns...)
	m.editor.includeIgnores = msg.includeIgnores
	m.editor.configBaseline = append(json.RawMessage(nil), msg.configDocument...)
	m.editor.hints = append([]string(nil), msg.hints...)
	m.resizeEditor()
	return m, nil
}

func (m Model) updateEditor(message tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.editor == nil {
		return m, nil
	}
	if m.editor.discardConfirm {
		switch message.String() {
		case "y", "Y":
			m.closeViewContext()
			m.closeTaskSurface(surfaceEditor)
		case "n", "N", "esc":
			m.editor.discardConfirm = false
		}
		return m, nil
	}
	if m.editor.saving {
		return m, nil
	}
	switch message.String() {
	case "esc":
		if m.editor.form != nil && m.editor.form.editing {
			return m, m.editor.form.update(message)
		}
		if m.editor.dirty() {
			m.editor.discardConfirm = true
		} else {
			m.closeViewContext()
			m.closeTaskSurface(surfaceEditor)
		}
		return m, nil
	case "ctrl+s":
		if m.editor.loading || m.editor.saving || m.editor.form == nil {
			return m, nil
		}
		return m.saveEditor()
	}
	m.editor.err = nil
	if m.editor.form == nil {
		return m, nil
	}
	return m, m.editor.form.update(message)
}

func (e *editorState) dirty() bool {
	return e.form != nil && e.form.dirty()
}

func (m *Model) resizeEditor() {
	if m.editor == nil {
		return
	}
	if m.editor.form != nil {
		m.editor.form.resize(max(24, m.width-4))
	}
}
