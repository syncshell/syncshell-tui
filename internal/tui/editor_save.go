// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// errConfigChanged reports a daemon document that moved past the editor's
// baseline, which a save must not overwrite. It does not say who changed it:
// after a lost answer that may have been this form.
var errConfigChanged = errors.New("the configuration is not the one this form started from; close it and open it again")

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
	if m.readOnly {
		m.editor().err = syncthing.ErrReadOnly
		return m, nil
	}
	save, err := m.prepareEditorSave(*m.editor())
	if err != nil {
		m.editor().err = err
		return m, nil
	}
	m.editor().saving = true
	m.editor().requestID = m.nextRequestID()
	requestID := m.editor().requestID
	ctx := m.currentViewContext()
	reconnect := save.editor.fullConfig() &&
		settingsConnectionFieldsChanged(save.editor.baseline, save.document)
	return m, func() tea.Msg {
		err := m.useSyncthingsDeviceID(ctx, &save)
		if err == nil {
			err = m.persistEditor(ctx, save)
		}
		return editorSavedMsg{
			generation: m.generation,
			requestID:  requestID,
			identity:   save.identity,
			err:        err,
			reconnect:  reconnect,
		}
	}
}

func (m Model) prepareEditorSave(editor editorState) (editorSave, error) {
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

// useSyncthingsDeviceID puts a new device's ID into Syncthing's own form. It
// may be typed in lowercase, with spaces or without dashes.
func (m Model) useSyncthingsDeviceID(ctx context.Context, save *editorSave) error {
	if !save.editor.add || save.editor.resourceKind != syncthing.ResourceDevice {
		return nil
	}
	identity, err := m.client.ValidateDeviceID(ctx, save.identity)
	if err != nil {
		return err
	}
	if identity == "" {
		return errors.New("this is not a valid device ID")
	}
	var device map[string]json.RawMessage
	if err := json.Unmarshal(save.document, &device); err != nil {
		return err
	}
	if device["deviceID"], err = json.Marshal(identity); err != nil {
		return err
	}
	for _, share := range save.shares {
		if share.after != nil {
			share.after["deviceID"] = identity
		}
	}
	save.identity = identity
	save.document, err = json.Marshal(device)
	return err
}

func (m Model) persistEditor(ctx context.Context, save editorSave) error {
	editor := save.editor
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
	var steps saveSteps
	if !m.writeEditorDocument(ctx, save, &steps) || !save.ignoreChanged {
		return steps.err()
	}
	if editor.section == syncthing.SectionDefaultFolder {
		steps.do("ignore patterns", func() error {
			defaults, err := json.Marshal(map[string]any{"lines": save.patterns})
			if err != nil {
				return err
			}
			return m.client.ReplaceSection(ctx, syncthing.SectionDefaultIgnores, defaults)
		})
		return steps.err()
	}
	if steps.do("ignore patterns", func() error {
		return m.client.ReplaceIgnorePatterns(ctx, save.identity, save.patterns)
	}) && resume {
		steps.do("resuming it", func() error { return m.client.SetFolderPaused(ctx, save.identity, false) })
	}
	return steps.err()
}

// pausedFolder sets paused in a folder document and reports whether the draft
// wanted the folder running.
func pausedFolder(document json.RawMessage) (json.RawMessage, bool, error) {
	var folder map[string]any
	if err := json.Unmarshal(document, &folder); err != nil {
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
		current, err := currentEditorDocument(ctx, m.client, editor)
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
	patterns, _, err := m.loadEditorIgnores(ctx, editor, editor.baseline)
	if err != nil {
		return err
	}
	if !slices.Equal(patterns, editor.ignoreBaseline) {
		return errConfigChanged
	}
	return nil
}

// writeEditorDocument reports whether everything before the ignore patterns
// was written.
func (m Model) writeEditorDocument(ctx context.Context, save editorSave, steps *saveSteps) bool {
	editor := save.editor
	switch editor.target() {
	case targetFullConfig:
		return m.writeConfigChanges(ctx, editor.baseline, save.document, steps)
	case targetIgnores:
		return steps.do("ignore patterns", func() error {
			return m.client.ReplaceIgnorePatterns(ctx, editor.ignoreFolderID, save.patterns)
		})
	case targetSection:
		return steps.do(strings.ReplaceAll(string(editor.section), "/", " "), func() error {
			return m.client.ReplaceSection(ctx, editor.section, save.document)
		})
	}
	if editor.add {
		what := string(editor.resourceKind) + " added"
		if editor.resourceKind == syncthing.ResourceFolder && save.ignoreChanged {
			what += ", still paused" // see persistEditor
		}
		// A folder can only name a device that exists, so the device comes first.
		return steps.do(what, func() error { return m.addResource(ctx, save) }) &&
			m.writeFolderShares(ctx, save.identity, save.shares, steps)
	}
	// An existing device: sharing first. A device that becomes untrusted
	// would otherwise lose every folder whose password is not written yet.
	return m.writeFolderShares(ctx, save.identity, save.shares, steps) &&
		m.writeResourceChanges(ctx, save, steps)
}

// writeResourceChanges sends only the changed fields. With the whole folder,
// Syncthing would add versioning parameters of the folder defaults to it, and
// one of them, cleanoutDays, deletes old versions.
func (m Model) writeResourceChanges(ctx context.Context, save editorSave, steps *saveSteps) bool {
	kind := save.editor.resourceKind
	fields, err := changedFields(save.editor.baseline, save.document)
	if err == nil && len(fields) == 0 {
		return true
	}
	return steps.do(string(kind), func() error {
		if err != nil {
			return err
		}
		return m.client.PatchResource(ctx, kind, save.editor.id, fields)
	})
}

// addResource adds what is not there yet. Syncthing's add replaces an entry of
// the same ID: one added elsewhere meanwhile, or this add itself after its
// answer was lost.
func (m Model) addResource(ctx context.Context, save editorSave) error {
	kind := save.editor.resourceKind
	if _, err := m.client.Resource(ctx, kind, save.identity); err == nil {
		return fmt.Errorf("%s is in Syncthing already, so nothing was saved; close this form and edit it there",
			save.identity)
	} else if !syncthing.IsHTTPStatus(err, http.StatusNotFound) {
		return err
	}
	return m.client.AddResource(ctx, kind, save.document)
}

// writeFolderShares changes only the edited device's entry in each folder,
// starting from the folder's current document so concurrent edits to other
// fields and members survive. A folder that fails does not stop the others.
func (m Model) writeFolderShares(ctx context.Context, deviceID string, shares []folderShare, steps *saveSteps) bool {
	all := true
	for _, share := range shares {
		all = steps.do("sharing of "+share.folderID, func() error {
			return m.writeFolderShare(ctx, deviceID, share)
		}) && all
	}
	return all
}

func (m Model) writeFolderShare(ctx context.Context, deviceID string, share folderShare) error {
	folder, err := m.currentSharedFolder(ctx, deviceID, share)
	if err != nil {
		return err
	}
	withMemberEntry(folder, deviceID, share.after)
	members, err := json.Marshal(folder["devices"])
	if err != nil {
		return err
	}
	return m.client.PatchResource(ctx, syncthing.ResourceFolder, share.folderID,
		map[string]json.RawMessage{"devices": members})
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

// saveSteps are the requests of one save. Syncthing has no transaction, so a
// later one can fail when others are already saved.
type saveSteps struct {
	saved  []string
	failed []error
}

// do runs one step and reports whether it worked; what names it to the user.
func (s *saveSteps) do(what string, write func() error) bool {
	if err := write(); err != nil {
		s.failed = append(s.failed, fmt.Errorf("%s: %w", what, err))
		return false
	}
	s.saved = append(s.saved, what)
	return true
}

func (s *saveSteps) err() error {
	switch {
	case len(s.failed) == 0:
		return nil
	case len(s.saved) == 0:
		return errors.Join(s.failed...)
	}
	return &savedPartly{done: "saved: " + strings.Join(s.saved, ", ") + "; not saved", err: errors.Join(s.failed...)}
}

// savedPartly is a change that failed after a part of it was done. The TUI says
// which part, reloads and lets the user go on from what is there now.
type savedPartly struct {
	done string
	err  error
}

func (e *savedPartly) Error() string { return e.done + ": " + e.err.Error() }

func (e *savedPartly) Unwrap() error { return e.err }

func (m Model) updateEditorSaved(msg editorSavedMsg) (Model, tea.Cmd) {
	if m.editor() == nil || msg.generation != m.generation ||
		msg.requestID != m.editor().requestID {
		return m, nil
	}
	m.editor().saving = false
	if partial := (*savedPartly)(nil); errors.As(msg.err, &partial) {
		m.closeOverlay()
		m.err = msg.err
		return m.startHydration()
	}
	if msg.err != nil {
		m.editor().err = msg.err
		return m, nil
	}
	kind := m.editor().resourceKind
	m.closeOverlay()
	switch kind {
	case syncthing.ResourceFolder:
		m.folderID = msg.identity
	case syncthing.ResourceDevice:
		m.deviceID = msg.identity
	}
	m.feedback = footerNote{text: "Configuration saved", role: roleSuccess}
	if msg.reconnect {
		m.feedback = footerNote{text: "Connection settings saved; update any credential file and restart the TUI", role: roleWarning}
		m.operation, m.restart = "", nil // nothing is read any more that could end them
		m.link = linkReconnect
		m.generation++
		return m, nil
	}
	return m.startHydration()
}

// configChange is one request that saves a part of the configuration.
type configChange struct {
	what  string
	write func() error
}

func (m Model) writeConfigChanges(ctx context.Context, baseline, document json.RawMessage, steps *saveSteps) bool {
	changes, err := m.configChanges(ctx, baseline, document)
	if err != nil {
		steps.failed = append(steps.failed, err)
		return false
	}
	for _, change := range changes {
		if !steps.do(change.what, change.write) {
			return false
		}
	}
	return true
}

// configChanges lists only what differs between two complete configs: options
// and gui field by field, folders and devices item by item, and any other
// changed top-level key whole. Edits made elsewhere to anything else survive.
// The gui comes last: with a new address the old one no longer answers.
func (m Model) configChanges(ctx context.Context, baseline, document json.RawMessage) ([]configChange, error) {
	var before, after map[string]json.RawMessage
	if err := errors.Join(json.Unmarshal(baseline, &before), json.Unmarshal(document, &after)); err != nil {
		return nil, err
	}
	var changes, gui []configChange
	whole := map[string]json.RawMessage{}
	for _, key := range sortedKeys(after) {
		if sameJSON(after[key], before[key]) {
			continue
		}
		switch key {
		case "options", "gui":
			fields, err := changedFields(before[key], after[key])
			if err != nil {
				return nil, err
			}
			change := configChange{key, func() error {
				return m.client.PatchSection(ctx, syncthing.ConfigSection(key), fields)
			}}
			if key == "gui" {
				gui = append(gui, change)
			} else {
				changes = append(changes, change)
			}
		case "folders", "devices":
			items, known, err := m.itemChanges(ctx, key, before[key], after[key])
			if err != nil {
				return nil, err
			}
			if !known {
				whole[key] = after[key]
			}
			changes = append(changes, items...)
		default:
			whole[key] = after[key]
		}
	}
	if len(whole) > 0 {
		changes = append(changes, configChange{strings.Join(sortedKeys(whole), ", "), func() error {
			return m.client.PatchConfig(ctx, whole)
		}})
	}
	return append(changes, gui...), nil
}

// itemChanges lists one request for each changed folder or device; known is
// false when items were added or removed.
func (m Model) itemChanges(ctx context.Context, key string, baseline, document json.RawMessage) (changes []configChange, known bool, err error) {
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
		return nil, false, err
	}
	after, err := index(document)
	if err != nil {
		return nil, false, err
	}
	if !slices.Equal(sortedKeys(before), sortedKeys(after)) {
		return nil, false, nil
	}
	for _, id := range sortedKeys(after) {
		fields, err := changedFields(before[id], after[id])
		if err != nil {
			return nil, false, err
		}
		if len(fields) > 0 {
			changes = append(changes, configChange{string(kind) + " " + shortID(id), func() error {
				return m.client.PatchResource(ctx, kind, id, fields)
			}})
		}
	}
	return changes, true, nil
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
