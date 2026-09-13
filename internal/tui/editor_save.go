// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
)

func (m Model) saveEditor() (Model, tea.Cmd) {
	editor := *m.editor
	var document json.RawMessage
	var maskedDocument json.RawMessage
	var configDocument json.RawMessage
	var patterns []string
	var ignoreChanged bool
	var err error
	if editor.form != nil {
		maskedDocument, err = editor.form.document()
		if err == nil {
			document, err = restoreSecrets(maskedDocument, editor.baseline)
		}
		if editor.includeIgnores {
			patterns, ignoreChanged = editor.form.multilineValue("__ignorePatterns")
		}
		if err == nil && editor.ignoreFolderID != "" {
			var ignoreDocument syncthing.IgnorePatterns
			err = json.Unmarshal(document, &ignoreDocument)
			patterns = ignoreDocument.Ignore
		}
	} else {
		err = errors.New("editor form is unavailable")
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
	if len(editor.configBaseline) > 0 {
		configDocument, err = editor.form.deviceConfigDocument(
			editor.configBaseline, maskedDocument, identity)
		if err == nil {
			err = m.validateDeviceConfigSharing(identity, configDocument)
		}
		if err != nil {
			m.editor.err = err
			return m, nil
		}
	}
	m.editor.saving = true
	m.editor.requestID++
	requestID := m.editor.requestID
	viewCtx := m.currentViewContext()
	reconnect := editor.section == syncthing.SectionGUI &&
		connectionFieldsChanged(editor.baseline, document)
	if editor.fullConfig() {
		reconnect = settingsConnectionFieldsChanged(editor.baseline, document)
	}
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
		if len(editor.configBaseline) > 0 {
			current, readErr := m.client.ConfigDocument(ctx)
			if readErr != nil {
				return editorSavedMsg{generation: m.generation, requestID: requestID,
					identity: identity, err: readErr}
			}
			if !sameJSON(current, editor.configBaseline) {
				return editorSavedMsg{generation: m.generation, requestID: requestID,
					identity: identity, stale: true}
			}
		} else if !editor.add {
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
		if ignoreChanged {
			currentPatterns, readErr := m.currentEditorIgnores(ctx, editor)
			if readErr != nil {
				return editorSavedMsg{generation: m.generation, requestID: requestID,
					identity: identity, err: readErr}
			}
			if !slices.Equal(currentPatterns, editor.ignoreBaseline) {
				return editorSavedMsg{generation: m.generation, requestID: requestID,
					identity: identity, stale: true}
			}
		}
		if len(editor.configBaseline) > 0 {
			err = m.client.ReplaceConfigDocument(ctx, configDocument)
		} else if editor.fullConfig() {
			err = m.client.ReplaceConfigDocument(ctx, document)
		} else if editor.logLevels {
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
		if err == nil && ignoreChanged {
			if editor.section == syncthing.SectionDefaultFolder {
				var defaults json.RawMessage
				defaults, err = json.Marshal(map[string]any{"lines": patterns})
				if err == nil {
					err = m.client.ReplaceSection(ctx, syncthing.SectionDefaultIgnores, defaults)
				}
			} else {
				err = m.client.ReplaceIgnorePatterns(ctx, identity, patterns)
			}
		}
		return editorSavedMsg{generation: m.generation, requestID: requestID,
			identity: identity, err: err, reconnect: reconnect}
	}
}

func (m Model) currentEditorIgnores(
	ctx context.Context,
	editor editorState,
) ([]string, error) {
	if editor.section == syncthing.SectionDefaultFolder || editor.add {
		document, err := m.client.Section(ctx, syncthing.SectionDefaultIgnores)
		if err != nil {
			return nil, err
		}
		var patterns struct {
			Lines []string `json:"lines"`
		}
		if err := json.Unmarshal(document, &patterns); err != nil {
			return nil, err
		}
		return patterns.Lines, nil
	}
	patterns, err := m.client.IgnorePatterns(ctx, editor.id)
	return patterns.Ignore, err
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
	m.closeTaskSurface(surfaceEditor)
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
	if editor.fullConfig() {
		return client.ConfigDocument(ctx)
	}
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
	if editor.fullConfig() {
		return "", nil
	}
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
