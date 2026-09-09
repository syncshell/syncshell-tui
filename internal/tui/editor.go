// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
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
	area           textarea.Model
	baseline       json.RawMessage
	initialDisplay string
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
}

func (m Model) openLogLevelEditor() (Model, tea.Cmd) {
	m.beginViewContext()
	m.editor = newEditor("Edit logging levels")
	m.editor.logLevels = true
	m.resizeEditor()
	return m, m.loadEditorCmd()
}

func (m Model) openIgnoreEditor(folderID string) (Model, tea.Cmd) {
	m.beginViewContext()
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
	generation int64
	requestID  int64
	document   json.RawMessage
	err        error
	hints      []string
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
	m.editor = newEditor("Edit " + strings.ReplaceAll(string(section), "/", " "))
	m.editor.section = section
	m.resizeEditor()
	return m, m.loadEditorCmd()
}

func newEditor(title string) *editorState {
	area := textarea.New()
	area.Prompt = ""
	area.ShowLineNumbers = true
	area.SetWidth(76)
	area.SetHeight(16)
	return &editorState{title: title, area: area, loading: true, requestID: 1}
}

func (m Model) loadEditorCmd() tea.Cmd {
	editor := *m.editor
	viewCtx := m.currentViewContext()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(viewCtx, 20*time.Second)
		defer cancel()
		var document json.RawMessage
		var hints []string
		var err error
		if editor.logLevels {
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
		return editorLoadedMsg{
			generation: m.generation,
			requestID:  editor.requestID,
			document:   document,
			err:        err,
			hints:      hints,
		}
	}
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
	display := ""
	var err error
	if m.editor.ignoreFolderID != "" {
		var patterns syncthing.IgnorePatterns
		if err = json.Unmarshal(msg.document, &patterns); err == nil {
			display = strings.Join(patterns.Ignore, "\n")
		}
	} else {
		display, err = displayJSON(msg.document)
	}
	if err != nil {
		m.editor.err = err
		return m, nil
	}
	m.editor.baseline = append(json.RawMessage(nil), msg.document...)
	m.editor.hints = append([]string(nil), msg.hints...)
	m.resizeEditor()
	m.editor.initialDisplay = display
	m.editor.area.SetValue(display)
	return m, m.editor.area.Focus()
}

func (m Model) updateEditor(message tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.editor == nil {
		return m, nil
	}
	if m.editor.discardConfirm {
		switch message.String() {
		case "y", "Y":
			m.closeViewContext()
			m.editor = nil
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
		if m.editor.area.Value() != m.editor.initialDisplay {
			m.editor.discardConfirm = true
		} else {
			m.closeViewContext()
			m.editor = nil
		}
		return m, nil
	case "ctrl+s":
		if m.editor.loading || m.editor.saving {
			return m, nil
		}
		return m.saveEditor()
	}
	var command tea.Cmd
	m.editor.area, command = m.editor.area.Update(message)
	m.editor.err = nil
	return m, command
}

func (m Model) saveEditor() (Model, tea.Cmd) {
	editor := *m.editor
	var document json.RawMessage
	var patterns []string
	var err error
	if editor.ignoreFolderID != "" {
		patterns = ignoreLines(editor.area.Value())
		document, err = json.Marshal(syncthing.IgnorePatterns{Ignore: patterns})
	} else {
		document, err = restoreSecrets([]byte(editor.area.Value()), editor.baseline)
	}
	if err != nil {
		m.editor.err = err
		return m, nil
	}
	identity, err := editorIdentity(editor, document)
	if err != nil {
		m.editor.err = err
		return m, nil
	}
	if err := m.validateEditorFields(editor, document); err != nil {
		m.editor.err = err
		return m, nil
	}
	m.editor.saving = true
	m.editor.requestID++
	requestID := m.editor.requestID
	viewCtx := m.currentViewContext()
	reconnect := editor.section == syncthing.SectionGUI &&
		connectionFieldsChanged(editor.baseline, document)
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(viewCtx, 25*time.Second)
		defer cancel()
		if editor.resourceKind == syncthing.ResourceDevice {
			normalized, validateErr := m.client.ValidateDeviceID(ctx, identity)
			if validateErr != nil {
				return editorSavedMsg{generation: m.generation, requestID: requestID,
					identity: identity, err: validateErr}
			}
			if normalized != identity {
				return editorSavedMsg{generation: m.generation, requestID: requestID,
					identity: identity,
					err:      errors.New("use the canonical device ID returned by Syncthing")}
			}
		}
		if !editor.add {
			current, readErr := currentEditorDocument(ctx, m.client, editor)
			if readErr != nil {
				return editorSavedMsg{generation: m.generation, requestID: requestID,
					identity: identity, err: readErr}
			}
			if !sameJSON(current, editor.baseline) {
				return editorSavedMsg{generation: m.generation, requestID: requestID,
					identity: identity, stale: true}
			}
		}
		if editor.logLevels {
			var levels map[string]string
			if decodeErr := json.Unmarshal(document, &levels); decodeErr != nil {
				err = errors.New("logging levels must be a JSON string map")
			} else {
				err = m.client.ReplaceLogLevels(ctx, levels)
			}
		} else if editor.ignoreFolderID != "" {
			err = m.client.ReplaceIgnorePatterns(ctx, editor.ignoreFolderID, patterns)
		} else if editor.section != "" {
			err = m.client.ReplaceSection(ctx, editor.section, document)
		} else if editor.add {
			err = m.client.AddResource(ctx, editor.resourceKind, document)
		} else {
			err = m.client.ReplaceResource(ctx, editor.resourceKind, editor.id, document)
		}
		return editorSavedMsg{generation: m.generation, requestID: requestID,
			identity: identity, err: err, reconnect: reconnect}
	}
}

func (m Model) updateEditorSaved(msg editorSavedMsg) (Model, tea.Cmd) {
	if m.editor == nil || msg.generation != m.generation ||
		msg.requestID != m.editor.requestID {
		return m, nil
	}
	m.editor.saving = false
	if msg.stale {
		m.editor.err = errors.New("configuration changed externally; close and reopen to review it")
		return m, nil
	}
	if msg.err != nil {
		m.editor.err = msg.err
		return m, nil
	}
	kind := m.editor.resourceKind
	m.closeViewContext()
	m.editor = nil
	if kind == syncthing.ResourceFolder {
		m.folderID = msg.identity
	} else if kind == syncthing.ResourceDevice {
		m.deviceID = msg.identity
	}
	m.feedback = "Configuration saved"
	if msg.reconnect {
		m.feedback = "Connection settings saved; update any credential file and restart the TUI"
		m.online = false
		m.stale = true
		m.reconnectRequired = true
		m.generation++
		return m, nil
	}
	return m.startHydration()
}

func currentEditorDocument(
	ctx context.Context,
	client client,
	editor editorState,
) (json.RawMessage, error) {
	if editor.section != "" {
		return client.Section(ctx, editor.section)
	}
	if editor.logLevels {
		facilities, err := client.LogFacilities(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(facilities.Levels)
	}
	if editor.ignoreFolderID != "" {
		patterns, err := client.IgnorePatterns(ctx, editor.ignoreFolderID)
		if err != nil {
			return nil, err
		}
		return json.Marshal(patterns)
	}
	return client.Resource(ctx, editor.resourceKind, editor.id)
}

func editorIdentity(editor editorState, document json.RawMessage) (string, error) {
	if editor.section != "" {
		return "", nil
	}
	if editor.logLevels {
		return "", nil
	}
	if editor.ignoreFolderID != "" {
		return editor.ignoreFolderID, nil
	}
	key := "id"
	if editor.resourceKind == syncthing.ResourceDevice {
		key = "deviceID"
	}
	identity, err := jsonString(document, key)
	if err != nil || strings.TrimSpace(identity) == "" {
		return "", fmt.Errorf("%s is required", key)
	}
	if !editor.add && identity != editor.id {
		return "", fmt.Errorf("%s cannot be changed while editing", key)
	}
	return identity, nil
}

func (m *Model) resizeEditor() {
	if m.editor == nil {
		return
	}
	m.editor.area.SetWidth(max(24, m.width-4))
	extra := 0
	if len(m.editor.hints) > 0 {
		extra = 1
	}
	m.editor.area.SetHeight(max(5, m.height-11-extra))
}
