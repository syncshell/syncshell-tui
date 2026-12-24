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
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// errConfigChanged reports a daemon document that moved past the editor's
// baseline, which a save must not overwrite.
var errConfigChanged = errors.New("configuration changed externally; close and reopen to review it")

// editorSave is one validated draft ready to be written.
type editorSave struct {
	editor        editorState
	identity      string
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
	ctx := m.currentViewContext()
	reconnect := save.editor.section == syncthing.SectionGUI &&
		connectionFieldsChanged(save.editor.baseline, save.document)
	if save.editor.fullConfig() {
		reconnect = settingsConnectionFieldsChanged(save.editor.baseline, save.document)
	}
	return m, func() tea.Msg {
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
	if editor.add && editor.resourceKind == syncthing.ResourceDevice {
		if field := editor.form.field("deviceID"); field != nil {
			field.input.SetValue(tidyDeviceID(field.input.Value()))
		}
	}
	masked, err := editor.form.document()
	if err == nil {
		save.document, err = restoreSecrets(masked, editor.baseline)
	}
	if editor.includeIgnores {
		save.patterns, save.ignoreChanged = editor.form.multilineValue("__ignorePatterns")
		// A new folder gets the patterns its form shows, also the default ones
		// that were left as they are.
		if (editor.add || editor.added != "") && len(save.patterns) > 0 {
			save.ignoreChanged = true
		}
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
	if editor.added != "" && editor.resourceKind == syncthing.ResourceFolder && save.ignoreChanged {
		// Finishing a half-done add: the patterns first, then the document,
		// which may resume the folder.
		if err := m.client.ReplaceIgnorePatterns(ctx, save.identity, save.patterns); err != nil {
			return err
		}
		return m.writeEditorDocument(ctx, save)
	}
	if err := m.writeEditorDocument(ctx, save); err != nil {
		return err
	}
	if !save.ignoreChanged {
		return nil
	}
	if editor.section != syncthing.SectionDefaultFolder {
		if err := m.client.ReplaceIgnorePatterns(ctx, save.identity, save.patterns); err != nil {
			if editor.add {
				return &addedPartly{identity: save.identity,
					done: "folder added and kept paused, but its ignore patterns were not set", err: err}
			}
			return err
		}
		if resume {
			if err := m.client.SetFolderPaused(ctx, save.identity, false); err != nil {
				return &addedPartly{identity: save.identity,
					done: "folder added with its ignore patterns, but it stays paused", err: err}
			}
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

// onlyOwnChanges reports whether every value that differs between baseline and
// current equals the draft. After a save that landed only partly, the landed
// part is the user's own and must not block the retry as an external change.
func onlyOwnChanges(current, baseline, draft json.RawMessage) bool {
	var now, before, mine any
	if json.Unmarshal(current, &now) != nil || json.Unmarshal(baseline, &before) != nil ||
		json.Unmarshal(draft, &mine) != nil {
		return false
	}
	return ownValues(now, before, mine)
}

func ownValues(now, before, mine any) bool {
	if reflect.DeepEqual(now, before) || reflect.DeepEqual(now, mine) {
		return true
	}
	switch now := now.(type) {
	case map[string]any:
		before, beforeOK := before.(map[string]any)
		mine, mineOK := mine.(map[string]any)
		if !beforeOK || !mineOK {
			return false
		}
		for key := range unionKeys(now, before, mine) {
			if !ownValues(now[key], before[key], mine[key]) {
				return false
			}
		}
		return true
	case []any:
		before, beforeOK := before.([]any)
		mine, mineOK := mine.([]any)
		if !beforeOK || !mineOK || len(now) != len(before) || len(now) != len(mine) {
			return false
		}
		for index := range now {
			if !ownValues(now[index], before[index], mine[index]) {
				return false
			}
		}
		return true
	}
	return false
}

func unionKeys(documents ...map[string]any) map[string]struct{} {
	keys := map[string]struct{}{}
	for _, document := range documents {
		for key := range document {
			keys[key] = struct{}{}
		}
	}
	return keys
}

// checkEditorBaseline returns errConfigChanged if anything the draft was based
// on has changed on the daemon.
func (m Model) checkEditorBaseline(ctx context.Context, save editorSave) error {
	editor := save.editor
	// A device this editor just added has no older version to compare with.
	if !editor.add && editor.added == "" {
		current, err := currentEditorDocument(ctx, m.client, editor)
		if err != nil {
			return err
		}
		if !sameJSON(current, editor.baseline) && !onlyOwnChanges(current, editor.baseline, save.document) {
			return errConfigChanged
		}
	}
	for _, share := range save.shares {
		if _, err := m.currentSharedFolder(ctx, save.identity, share); err != nil {
			return err
		}
	}
	if !save.ignoreChanged || editor.added != "" {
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
		return m.writeConfigChanges(ctx, editor.baseline, save.document)
	case targetIgnores:
		return m.client.ReplaceIgnorePatterns(ctx, editor.ignoreFolderID, save.patterns)
	case targetSection:
		if editor.section != syncthing.SectionOptions && editor.section != syncthing.SectionGUI {
			return m.client.ReplaceSection(ctx, editor.section, save.document)
		}
		fields, err := changedFields(editor.baseline, save.document)
		if err != nil || len(fields) == 0 {
			return err
		}
		return m.client.PatchSection(ctx, editor.section, fields)
	}
	if editor.add {
		// Syncthing's add replaces one of the same ID, which somebody may have
		// added meanwhile; the app's picture of Syncthing can be a second old.
		if m.resourceExists(ctx, editor.resourceKind, save.identity) {
			return fmt.Errorf("%s was added meanwhile elsewhere, so nothing was saved; close this form and edit it there",
				save.identity)
		}
		// A folder can only name a device that exists, so the device comes first.
		err := m.client.AddResource(ctx, editor.resourceKind, save.document)
		if err != nil && m.addLanded(ctx, save) {
			err = nil // only the answer was lost
		}
		if err != nil || len(save.shares) == 0 {
			return err
		}
		if err := m.writeFolderShares(ctx, save.identity, save.shares); err != nil {
			return &addedPartly{identity: save.identity, done: "device saved, but sharing was not updated", err: err}
		}
		return nil
	}
	// An existing device: sharing first. A device that becomes untrusted
	// would otherwise lose every folder whose password is not written yet.
	if len(save.shares) > 0 {
		if err := m.writeFolderShares(ctx, save.identity, save.shares); err != nil {
			return fmt.Errorf("sharing was not updated, so the device was not saved: %w", err)
		}
	}
	return m.client.ReplaceResource(ctx, editor.resourceKind, editor.id, save.document)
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
	return errors.Join(failures...)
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
	// An entry already as wanted was written by an earlier, half-failed try
	// of this very save; only another value is somebody else's change.
	if entry := memberEntry(folder, deviceID); !reflect.DeepEqual(entry, share.before) &&
		!reflect.DeepEqual(entry, share.after) {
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

// tidyDeviceID writes a typed device ID the way Syncthing does: upper case,
// in groups of seven. Lowercase, spaces and missing dashes are still the
// same ID; Syncthing checks the result.
func tidyDeviceID(value string) string {
	plain := strings.ToUpper(strings.Map(func(character rune) rune {
		if character == '-' || unicode.IsSpace(character) {
			return -1
		}
		return character
	}, value))
	if len(plain) != 56 {
		return strings.TrimSpace(value)
	}
	groups := make([]string, 0, 8)
	for start := 0; start < len(plain); start += 7 {
		groups = append(groups, plain[start:start+7])
	}
	return strings.Join(groups, "-")
}

// addLanded reports whether a failed add reached Syncthing anyway: the
// resource exists now, as it was sent. Saving again would otherwise only say
// that its ID is taken.
func (m Model) addLanded(ctx context.Context, save editorSave) bool {
	current, err := m.client.Resource(ctx, save.editor.resourceKind, save.identity)
	if err != nil {
		return false
	}
	var now, sent map[string]any
	if json.Unmarshal(current, &now) != nil || json.Unmarshal(save.document, &sent) != nil {
		return false
	}
	switch save.editor.resourceKind {
	case syncthing.ResourceFolder:
		return textField(now, "id") == save.identity && textField(now, "path") == textField(sent, "path")
	case syncthing.ResourceDevice:
		return textField(now, "deviceID") == save.identity
	}
	return false
}

// resourceExists reports a folder or device that Syncthing has under the ID.
func (m Model) resourceExists(ctx context.Context, kind syncthing.ResourceKind, identity string) bool {
	current, err := m.client.Resource(ctx, kind, identity)
	if err != nil {
		return false
	}
	var now map[string]any
	if json.Unmarshal(current, &now) != nil {
		return false
	}
	if kind == syncthing.ResourceDevice {
		return textField(now, "deviceID") == identity
	}
	return textField(now, "id") == identity
}

// addedPartly is a folder or device that was added while a later step of the
// same save failed; done says what landed.
type addedPartly struct {
	identity string
	done     string
	err      error
}

func (e *addedPartly) Error() string { return e.done + ": " + e.err.Error() }

func (e *addedPartly) Unwrap() error { return e.err }

func (m Model) updateEditorSaved(msg editorSavedMsg) (Model, tea.Cmd) {
	if m.editor() == nil || msg.generation != m.generation ||
		msg.requestID != m.editor().requestID {
		return m, nil
	}
	m.editor().saving = false
	if msg.err != nil {
		m.editor().err = msg.err
		if partial := (*addedPartly)(nil); errors.As(msg.err, &partial) {
			// The device exists now: the next save finishes its sharing.
			m.editor().add, m.editor().id, m.editor().added = false, partial.identity, partial.identity
		}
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
		text := "Connection settings saved; update any credential file and restart the TUI"
		// The new generation drops every result still on its way, so a write
		// running beside the save can never free the slot itself.
		if m.operation != "" {
			text += "; the result of " + m.operation + " is unknown"
			m.operation = ""
		}
		m.feedback = footerNote{text: text, role: roleWarning}
		m.link = linkReconnect
		m.generation++
		return m, nil
	}
	return m.startHydration()
}

// writeConfigChanges writes only what differs between two complete configs:
// options and gui field by field, folders and devices item by item, and any
// other changed top-level key whole. Edits made elsewhere to anything else
// survive.
func (m Model) writeConfigChanges(ctx context.Context, baseline, document json.RawMessage) error {
	var before, after map[string]json.RawMessage
	if err := json.Unmarshal(baseline, &before); err != nil {
		return err
	}
	if err := json.Unmarshal(document, &after); err != nil {
		return err
	}
	whole := map[string]json.RawMessage{}
	for key, value := range after {
		if sameJSON(value, before[key]) {
			continue
		}
		var err error
		switch key {
		case "options", "gui":
			var fields map[string]json.RawMessage
			if fields, err = changedFields(before[key], value); err == nil {
				err = m.client.PatchSection(ctx, syncthing.ConfigSection(key), fields)
			}
		case "folders", "devices":
			var patched bool
			if patched, err = m.patchItems(ctx, key, before[key], value); err == nil && !patched {
				whole[key] = value
			}
		default:
			whole[key] = value
		}
		if err != nil {
			return err
		}
	}
	if len(whole) == 0 {
		return nil
	}
	return m.client.PatchConfig(ctx, whole)
}

// patchItems patches each changed folder or device; it reports false, writing
// nothing, when items were added or removed.
func (m Model) patchItems(ctx context.Context, key string, baseline, document json.RawMessage) (bool, error) {
	kind, idKey := syncthing.ResourceFolder, "id"
	if key == "devices" {
		kind, idKey = syncthing.ResourceDevice, "deviceID"
	}
	index := func(raw json.RawMessage) (map[string]json.RawMessage, error) {
		var items []map[string]json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, err
		}
		byID := map[string]json.RawMessage{}
		for _, item := range items {
			var id string
			_ = json.Unmarshal(item[idKey], &id)
			byID[id], _ = json.Marshal(item)
		}
		return byID, nil
	}
	before, err := index(baseline)
	if err != nil {
		return false, err
	}
	after, err := index(document)
	if err != nil || len(before) != len(after) {
		return false, err
	}
	for id := range after {
		if _, ok := before[id]; !ok {
			return false, nil
		}
	}
	for id, item := range after {
		fields, err := changedFields(before[id], item)
		if err == nil && len(fields) > 0 {
			err = m.client.PatchResource(ctx, kind, id, fields)
		}
		if err != nil {
			return true, err
		}
	}
	return true, nil
}

// changedFields lists the top-level fields of document that differ from
// baseline; settings forms never remove fields.
func changedFields(baseline, document json.RawMessage) (map[string]json.RawMessage, error) {
	var before, after map[string]json.RawMessage
	if err := json.Unmarshal(baseline, &before); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(document, &after); err != nil {
		return nil, err
	}
	for key, value := range after {
		if sameJSON(value, before[key]) {
			delete(after, key)
		}
	}
	return after, nil
}

func currentEditorDocument(ctx context.Context, client Client, editor editorState) (json.RawMessage, error) {
	switch editor.target() {
	case targetFullConfig:
		return client.ConfigDocument(ctx)
	case targetSection:
		return client.Section(ctx, editor.section)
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
	case targetFullConfig, targetSection:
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
