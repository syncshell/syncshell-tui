// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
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
	settings       bool
	advanced       bool
	initialTab     string
	ignoreBaseline []string
	includeIgnores bool
	configBaseline json.RawMessage
	// added is a device this editor added whose sharing then failed; a retry
	// edits it instead of adding it again.
	added string
	// defaultPath is the default folder path, where new folders get a directory.
	defaultPath string
}

func (m Model) openSettingsEditor(tab string) (Model, tea.Cmd) {
	m.beginViewContext()
	m.task = newEditor("Settings")
	m.editor().settings = true
	m.editor().initialTab = tab
	m.resizeEditor()
	return m, m.loadEditorCmd()
}

func (m Model) openAdvancedEditor() (Model, tea.Cmd) {
	m.beginViewContext()
	m.task = newEditor("Advanced Configuration")
	m.editor().advanced = true
	m.resizeEditor()
	return m, m.loadEditorCmd()
}

func (e editorState) fullConfig() bool {
	return e.settings || e.advanced
}

// editorTarget is the daemon document an editor reads and writes.
type editorTarget uint8

const (
	targetResource editorTarget = iota
	targetFullConfig
	targetIgnores
	targetSection
)

func (e editorState) target() editorTarget {
	switch {
	case e.fullConfig():
		return targetFullConfig
	case e.ignoreFolderID != "":
		return targetIgnores
	case e.section != "":
		return targetSection
	default:
		return targetResource
	}
}

func (m Model) openIgnoreEditor(folderID string) (Model, tea.Cmd) {
	m.beginViewContext()
	m.task = newEditor("Edit ignore patterns")
	m.editor().ignoreFolderID = folderID
	m.resizeEditor()
	return m, m.loadEditorCmd()
}

func (m Model) openShareEditor(folderID, deviceID string) (Model, tea.Cmd) {
	updated, command := m.openResourceEditor(syncthing.ResourceFolder, folderID, false)
	updated.editor().shareDeviceID = deviceID
	return updated, command
}

func (m Model) openPrefilledResourceEditor(
	kind syncthing.ResourceKind,
	prefill map[string]any,
) (Model, tea.Cmd) {
	updated, command := m.openResourceEditor(kind, "", true)
	updated.editor().prefill = prefill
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
	m.task = newEditor(title)
	m.editor().resourceKind = kind
	m.editor().id = id
	m.editor().add = add
	m.resizeEditor()
	return m, m.loadEditorCmd()
}

func (m Model) openSectionEditor(section syncthing.ConfigSection) (Model, tea.Cmd) {
	m.beginViewContext()
	m.task = newEditor("Edit " + strings.ReplaceAll(string(section), "/", " "))
	m.editor().section = section
	m.resizeEditor()
	return m, m.loadEditorCmd()
}

func newEditor(title string) *editorState {
	return &editorState{title: title, loading: true, requestID: 1}
}

func (m Model) loadEditorCmd() tea.Cmd {
	editor := *m.editor()
	ctx := m.currentViewContext()
	return func() tea.Msg {
		msg := m.loadEditor(ctx, editor)
		msg.generation = m.generation
		msg.requestID = editor.requestID
		return msg
	}
}

func (m Model) loadEditor(ctx context.Context, editor editorState) editorLoadedMsg {
	msg := m.loadEditorDocument(ctx, editor)
	if msg.err == nil && editor.resourceKind == syncthing.ResourceDevice {
		msg.configDocument, msg.err = m.client.ConfigDocument(ctx)
	}
	if msg.err != nil {
		return msg
	}
	patterns, include, err := m.loadEditorIgnores(ctx, editor, msg.document)
	if err != nil {
		msg.hints = append(msg.hints, "ignore patterns unavailable: "+err.Error())
		return msg
	}
	msg.ignorePatterns, msg.includeIgnores = patterns, include
	return msg
}

func (m Model) loadEditorDocument(ctx context.Context, editor editorState) editorLoadedMsg {
	var msg editorLoadedMsg
	switch editor.target() {
	case targetFullConfig:
		msg.document, msg.err = m.client.ConfigDocument(ctx)
		if msg.err == nil {
			var err error
			msg.themes, err = m.client.Themes(ctx)
			if err == nil {
				msg.hints = appendThemeHint(msg.hints, msg.themes)
			}
		}
	case targetIgnores:
		patterns, err := m.client.IgnorePatterns(ctx, editor.ignoreFolderID)
		msg.err = err
		if err == nil {
			msg.document, msg.err = json.Marshal(patterns)
		}
	case targetSection:
		msg.document, msg.err = m.client.Section(ctx, editor.section)
		if msg.err == nil && editor.section == syncthing.SectionGUI {
			themes, _ := m.client.Themes(ctx)
			msg.hints = appendThemeHint(msg.hints, themes)
			if m.snapshot.System.GUIAddressOverridden {
				msg.hints = append(msg.hints,
					"GUI address is overridden by daemon startup options")
			}
		}
	case targetResource:
		if !editor.add {
			msg.document, msg.err = m.client.Resource(ctx, editor.resourceKind, editor.id)
			break
		}
		msg.document, msg.err = m.client.DefaultResource(ctx, editor.resourceKind)
		if msg.err == nil && editor.resourceKind == syncthing.ResourceFolder {
			id, err := m.client.RandomString(ctx, 10)
			msg.err = err
			if err == nil {
				msg.document, msg.err = setJSONIdentity(msg.document, "id", id)
			}
		}
	}
	return msg
}

func appendThemeHint(hints, themes []string) []string {
	if len(themes) == 0 {
		return hints
	}
	return append(hints, "available GUI themes: "+strings.Join(themes, ", "))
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
	editor := m.editor()
	if editor == nil || msg.generation != m.generation || msg.requestID != editor.requestID {
		return m, nil
	}
	editor.loading = false
	if msg.err != nil {
		editor.err = msg.err
		return m, nil
	}
	if editor.add && editor.resourceKind == syncthing.ResourceFolder {
		var defaults map[string]any
		if json.Unmarshal(msg.document, &defaults) == nil {
			editor.defaultPath = textField(defaults, "path")
		}
	}
	document, err := m.prepareEditorDocument(*editor, msg.document)
	if err != nil {
		editor.err = err
		return m, nil
	}
	var config map[string]any
	if len(msg.configDocument) > 0 {
		masked, err := transformSecrets(msg.configDocument, nil)
		if err != nil || json.Unmarshal(masked, &config) != nil {
			editor.err = errors.New("syncthing returned invalid configuration")
			return m, nil
		}
	}
	editor.form, err = newDocumentForm(*editor, document, formContext{
		myID:           m.snapshot.System.MyID,
		devices:        m.snapshot.Config.Devices,
		ignorePatterns: msg.ignorePatterns,
		includeIgnores: msg.includeIgnores,
		themes:         msg.themes,
		config:         config,
	})
	if err != nil {
		editor.err = err
		return m, nil
	}
	editor.form.selectTab(editor.initialTab)
	editor.baseline = slices.Clone(document)
	editor.ignoreBaseline = slices.Clone(msg.ignorePatterns)
	editor.includeIgnores = msg.includeIgnores
	editor.configBaseline = slices.Clone(msg.configDocument)
	editor.hints = slices.Clone(msg.hints)
	m.resizeEditor()
	return m, nil
}

// daemonPathIn joins a name to a directory with the daemon's separator; the
// daemon may run on another system than the TUI.
func (m Model) daemonPathIn(directory, name string) string {
	separator := cmp.Or(m.snapshot.System.PathSeparator, "/")
	name = strings.NewReplacer("/", "_", "\\", "_").Replace(name)
	return strings.TrimRight(directory, "/\\") + separator + name
}

// prepareEditorDocument applies offered values and folder memberships that the
// user should review before anything is saved.
func (m Model) prepareEditorDocument(
	editor editorState,
	document json.RawMessage,
) (json.RawMessage, error) {
	if len(editor.prefill) > 0 {
		var object map[string]any
		if err := json.Unmarshal(document, &object); err != nil {
			return nil, errors.New("syncthing returned invalid default configuration")
		}
		// The default folder path is where new folders go, not a folder: like
		// Syncthing's web page, an offered folder gets its own directory in it.
		if base := textField(object, "path"); editor.add && editor.resourceKind == syncthing.ResourceFolder && base != "" {
			if name := cmp.Or(textField(editor.prefill, "label"), textField(editor.prefill, "id")); name != "" {
				object["path"] = m.daemonPathIn(base, name)
			}
		}
		maps.Copy(object, editor.prefill)
		var err error
		document, err = json.Marshal(object)
		if err != nil {
			return nil, errors.New("could not prepare offered configuration")
		}
	}
	if editor.resourceKind != syncthing.ResourceFolder ||
		!editor.add && editor.shareDeviceID == "" {
		return document, nil
	}
	var object map[string]any
	if err := json.Unmarshal(document, &object); err != nil {
		return nil, errors.New("syncthing returned invalid folder configuration")
	}
	deviceIDs := []string{editor.shareDeviceID}
	if editor.add {
		deviceIDs = append(deviceIDs, m.snapshot.System.MyID)
	}
	for _, deviceID := range deviceIDs {
		if deviceID != "" {
			appendFolderMember(object, deviceID)
		}
	}
	document, err := json.Marshal(object)
	if err != nil {
		return nil, errors.New("could not prepare folder sharing")
	}
	return document, nil
}

func (m Model) updateEditor(message tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.editor() == nil {
		return m, nil
	}
	if m.editor().discardConfirm {
		switch message.String() {
		case "y", "Y":
			if m.editor().saving {
				m.feedback = savingFeedback
				return m, nil
			}
			m.closeViewContext()
			m.task = nil
		case "n", "N", "esc":
			m.editor().discardConfirm = false
		}
		return m, nil
	}
	if m.editor().saving {
		return m, nil
	}
	switch message.String() {
	case "esc":
		if m.editor().form != nil && m.editor().form.editing {
			return m, m.editor().form.update(message)
		}
		if m.editor().dirty() {
			m.editor().discardConfirm = true
		} else {
			m.closeViewContext()
			m.task = nil
		}
		return m, nil
	case "ctrl+s":
		if m.editor().loading || m.editor().saving || m.editor().form == nil {
			return m, nil
		}
		return m.saveEditor()
	}
	m.editor().err = nil
	if m.editor().form == nil {
		return m, nil
	}
	return m, m.editor().form.update(message)
}

func (e *editorState) dirty() bool {
	return e.form != nil && e.form.dirty()
}

func (m *Model) resizeEditor() {
	if m.editor() == nil {
		return
	}
	if m.editor().form != nil {
		m.editor().form.resize(max(24, m.width-4), max(5, m.height-9))
	}
}
