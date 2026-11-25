// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// errConfigChanged reports a daemon document that moved past the editor's
// baseline, which a save must not overwrite.
var errConfigChanged = errors.New("configuration changed externally; close and reopen to review it")

// editorSave is one validated draft ready to be written.
type editorSave struct {
	editor         editorState
	identity       string
	document      json.RawMessage
	shares        []folderShare
	patterns      []string
	ignoreChanged bool
}

func (m Model) saveEditor() (Model, tea.Cmd) {
	save, err := m.prepareEditorSave(*m.editor())
	if err != nil {
		m.editor().err = err
		return m, nil
	}
	m.editor().saving = true
	m.editor().requestID++
	requestID := m.editor().requestID
	viewCtx := m.currentViewContext()
	reconnect := save.editor.section == syncthing.SectionGUI &&
		connectionFieldsChanged(save.editor.baseline, save.document)
	if save.editor.fullConfig() {
		reconnect = settingsConnectionFieldsChanged(save.editor.baseline, save.document)
	}
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(viewCtx, 25*time.Second)
		defer cancel()
		return editorSavedMsg{
			generation: m.generation,
			requestID:  requestID,
			identity:   save.identity,
			err:        m.persistEditor(ctx, save),
			reconnect:  reconnect,
		}
	}
}

func (m Model) prepareEditorSave(editor editorState) (editorSave, error) {
	if editor.form == nil {
		return editorSave{}, errors.New("editor form is unavailable")
	}
	save := editorSave{editor: editor}
	masked, err := editor.form.document()
	if err == nil {
		save.document, err = restoreSecrets(masked, editor.baseline)
	}
	if editor.includeIgnores {
		save.patterns, save.ignoreChanged = editor.form.multilineValue("__ignorePatterns")
	}
	if err == nil && editor.target() == targetIgnores {
		var ignores syncthing.IgnorePatterns
		err = json.Unmarshal(save.document, &ignores)
		save.patterns = ignores.Ignore
	}
	if err != nil {
		return editorSave{}, err
	}
	if save.identity, err = editorIdentity(editor, save.document); err != nil {
		return editorSave{}, err
	}
	if err := m.validateEditorFields(editor, save.document); err != nil {
		return editorSave{}, err
	}
	if len(editor.configBaseline) > 0 {
		var config json.RawMessage
		config, err = editor.form.deviceConfigDocument(editor.configBaseline, masked, save.identity)
		if err == nil {
			err = m.validateDeviceConfigSharing(save.identity, config)
		}
		if err == nil {
			save.shares, err = folderShareChanges(editor.configBaseline, config, save.identity)
		}
		if err != nil {
			return editorSave{}, err
		}
	}
	return save, nil
}

func (m Model) persistEditor(ctx context.Context, save editorSave) error {
	editor := save.editor
	if editor.resourceKind == syncthing.ResourceDevice {
		normalized, err := m.client.ValidateDeviceID(ctx, save.identity)
		if err != nil {
			return err
		}
		if normalized != save.identity {
			return errors.New("use the canonical device ID returned by Syncthing")
		}
	}
	if err := m.checkEditorBaseline(ctx, save); err != nil {
		return err
	}
	resume := false
	if editor.add && editor.resourceKind == syncthing.ResourceFolder && save.ignoreChanged {
		// Like the Syncthing GUI, a new folder starts paused so its ignore
		// patterns apply before the first scan.
		var err error
		if save.document, resume, err = pausedFolder(save.document); err != nil {
			return err
		}
	}
	if err := m.writeEditorDocument(ctx, save); err != nil {
		return err
	}
	if !save.ignoreChanged {
		return nil
	}
	if editor.section != syncthing.SectionDefaultFolder {
		if err := m.client.ReplaceIgnorePatterns(ctx, save.identity, save.patterns); err != nil {
			return err
		}
		if resume {
			return m.client.SetFolderPaused(ctx, save.identity, false)
		}
		return nil
	}
	defaults, err := json.Marshal(map[string]any{"lines": save.patterns})
	if err != nil {
		return err
	}
	return m.client.ReplaceSection(ctx, syncthing.SectionDefaultIgnores, defaults)
}

// pausedFolder sets paused in a folder document and reports whether the draft
// wanted the folder running.
func pausedFolder(document json.RawMessage) (json.RawMessage, bool, error) {
	decoder := json.NewDecoder(bytes.NewReader(document))
	decoder.UseNumber()
	var folder map[string]any
	if err := decoder.Decode(&folder); err != nil {
		return nil, false, err
	}
	paused, _ := folder["paused"].(bool)
	folder["paused"] = true
	updated, err := json.Marshal(folder)
	return updated, !paused, err
}

// checkEditorBaseline returns errConfigChanged if anything the draft was based
// on has changed on the daemon.
func (m Model) checkEditorBaseline(ctx context.Context, save editorSave) error {
	editor := save.editor
	if !editor.add {
		current, err := currentEditorDocument(ctx, m.client, m.client, editor)
		if err != nil {
			return err
		}
		if !sameJSON(current, editor.baseline) {
			return errConfigChanged
		}
	}
	for _, share := range save.shares {
		if _, err := m.currentSharedFolder(ctx, save.identity, share); err != nil {
			return err
		}
	}
	if !save.ignoreChanged {
		return nil
	}
	patterns, err := m.currentEditorIgnores(ctx, editor)
	if err != nil {
		return err
	}
	if !slices.Equal(patterns, editor.ignoreBaseline) {
		return errConfigChanged
	}
	return nil
}

func (m Model) writeEditorDocument(ctx context.Context, save editorSave) error {
	editor := save.editor
	switch editor.target() {
	case targetFullConfig:
		return m.client.ReplaceConfigDocument(ctx, save.document)
	case targetLogLevels:
		var levels map[string]string
		if err := json.Unmarshal(save.document, &levels); err != nil {
			return errors.New("logging levels must be a JSON string map")
		}
		return m.client.ReplaceLogLevels(ctx, levels)
	case targetIgnores:
		return m.client.ReplaceIgnorePatterns(ctx, editor.ignoreFolderID, save.patterns)
	case targetSection:
		return m.client.ReplaceSection(ctx, editor.section, save.document)
	}
	var err error
	if editor.add {
		err = m.client.AddResource(ctx, editor.resourceKind, save.document)
	} else {
		err = m.client.ReplaceResource(ctx, editor.resourceKind, editor.id, save.document)
	}
	if err != nil || len(save.shares) == 0 {
		return err
	}
	return m.writeFolderShares(ctx, save.identity, save.shares)
}

// writeFolderShares changes only the edited device's entry in each folder,
// starting from the folder's current document so concurrent edits to other
// fields and members survive. Syncthing has no multi-object transaction, so a
// failure names each folder whose sharing was not updated.
func (m Model) writeFolderShares(ctx context.Context, deviceID string, shares []folderShare) error {
	var failures []error
	for _, share := range shares {
		if err := m.writeFolderShare(ctx, deviceID, share); err != nil {
			failures = append(failures, fmt.Errorf("folder %s: %w", share.folderID, err))
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("device saved, but sharing was not updated: %w", errors.Join(failures...))
	}
	return nil
}

func (m Model) writeFolderShare(ctx context.Context, deviceID string, share folderShare) error {
	folder, err := m.currentSharedFolder(ctx, deviceID, share)
	if err != nil {
		return err
	}
	withMemberEntry(folder, deviceID, share.after)
	updated, err := json.Marshal(folder)
	if err != nil {
		return err
	}
	return m.client.ReplaceResource(ctx, syncthing.ResourceFolder, share.folderID, updated)
}

// currentSharedFolder reads a folder and refuses it when the device's entry
// moved past the draft's baseline; other changes to the folder are kept.
func (m Model) currentSharedFolder(
	ctx context.Context,
	deviceID string,
	share folderShare,
) (map[string]any, error) {
	document, err := m.client.Resource(ctx, syncthing.ResourceFolder, share.folderID)
	if err != nil {
		return nil, err
	}
	var folder map[string]any
	if err := json.Unmarshal(document, &folder); err != nil || folder == nil {
		return nil, errors.New("folder configuration must be a JSON object")
	}
	if !reflect.DeepEqual(memberEntry(folder, deviceID), share.before) {
		return nil, errConfigChanged
	}
	return folder, nil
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
	if m.editor() == nil || msg.generation != m.generation ||
		msg.requestID != m.editor().requestID {
		return m, nil
	}
	m.editor().saving = false
	if msg.err != nil {
		m.editor().err = msg.err
		return m, nil
	}
	kind := m.editor().resourceKind
	m.closeViewContext()
	m.task = nil
	switch kind {
	case syncthing.ResourceFolder:
		m.folderID = msg.identity
	case syncthing.ResourceDevice:
		m.deviceID = msg.identity
	}
	m.feedback = footerNote{text: "Configuration saved", role: roleSuccess}
	if msg.reconnect {
		m.feedback = footerNote{text: "Connection settings saved; update any credential file and restart the TUI", role: roleWarning}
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
	client configClient,
	levels actionClient,
	editor editorState,
) (json.RawMessage, error) {
	switch editor.target() {
	case targetFullConfig:
		return client.ConfigDocument(ctx)
	case targetSection:
		return client.Section(ctx, editor.section)
	case targetLogLevels:
		facilities, err := levels.LogFacilities(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(facilities.Levels)
	case targetIgnores:
		patterns, err := client.IgnorePatterns(ctx, editor.ignoreFolderID)
		if err != nil {
			return nil, err
		}
		return json.Marshal(patterns)
	default:
		return client.Resource(ctx, editor.resourceKind, editor.id)
	}
}

func editorIdentity(editor editorState, document json.RawMessage) (string, error) {
	switch editor.target() {
	case targetFullConfig, targetSection, targetLogLevels:
		return "", nil
	case targetIgnores:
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
