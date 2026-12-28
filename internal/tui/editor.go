// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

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

	"github.com/charmbracelet/x/ansi"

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
	// defaultPath is the default folder path, where new folders get a directory.
	defaultPath string
}

// openEditor shows an editor and starts to read its document.
func (m Model) openEditor(editor editorState) (Model, tea.Cmd) {
	m.beginViewContext()
	editor.loading, editor.requestID = true, m.nextRequestID()
	m.task = &editor
	return m, m.loadEditorCmd()
}

func (m Model) openSettingsEditor(tab string) (Model, tea.Cmd) {
	return m.openEditor(editorState{title: "Settings", settings: true, initialTab: tab})
}

func (m Model) openSectionEditor(section syncthing.ConfigSection) (Model, tea.Cmd) {
	return m.openEditor(editorState{title: "Edit " + strings.ReplaceAll(string(section), "/", " "), section: section})
}

func (m Model) openResourceEditor(kind syncthing.ResourceKind, id string) (Model, tea.Cmd) {
	return m.openEditor(editorState{title: "Edit " + string(kind), resourceKind: kind, id: id})
}

// openNewResourceEditor adds a folder or device; prefill is what an offer
// already says of it.
func (m Model) openNewResourceEditor(kind syncthing.ResourceKind, prefill map[string]any) (Model, tea.Cmd) {
	return m.openEditor(editorState{title: "Add " + string(kind), resourceKind: kind, add: true, prefill: prefill})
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
	if editor.add {
		msg.document, msg.err = m.newResourceDocument(ctx, editor.resourceKind)
		return msg
	}
	msg.document, msg.err = currentEditorDocument(ctx, m.client, editor)
	if msg.err == nil && editor.fullConfig() {
		var err error
		if msg.themes, err = m.client.Themes(ctx); err == nil {
			msg.hints = appendThemeHint(msg.hints, msg.themes)
		}
	}
	return msg
}

// newResourceDocument is what Syncthing starts a new folder or device with.
func (m Model) newResourceDocument(ctx context.Context, kind syncthing.ResourceKind) (json.RawMessage, error) {
	document, err := m.client.DefaultResource(ctx, kind)
	if err != nil || kind != syncthing.ResourceFolder {
		return document, err
	}
	id, err := m.client.RandomString(ctx, 10)
	if err != nil {
		return nil, err
	}
	return setJSONIdentity(document, "id", id)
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
		if deviceID != "" && memberEntry(object, deviceID) == nil {
			withMemberEntry(object, deviceID, map[string]any{"deviceID": deviceID, "encryptionPassword": ""})
		}
	}
	document, err := json.Marshal(object)
	if err != nil {
		return nil, errors.New("could not prepare folder sharing")
	}
	return document, nil
}

func (m Model) updateEditor(message tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.editor().discardConfirm {
		switch message.String() {
		case "y", "Y":
			m.closeOverlay()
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
			m.closeOverlay()
		}
		return m, nil
	case "ctrl+s":
		if m.editor().loading || m.editor().form == nil {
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
	if editor := m.editor(); editor != nil && editor.form != nil {
		editor.form.resize(max(24, m.width-4), m.formHeight())
	}
}

// formHeight is what the title, the secrets note and the frame leave.
func (m Model) formHeight() int { return max(5, m.rows()-9) }

func (m Model) editorView() string {
	lines := []string{m.styles.selected.Render(sanitize(m.editor().title)), ""}
	if m.editor().loading {
		return strings.Join(append(lines, "Loading configuration..."), "\n")
	}
	if m.editor().err != nil {
		lines = append(lines, m.styles.danger.Render(sanitize(m.editor().err.Error())), "")
	}
	if m.editor().discardConfirm {
		lines = append(lines,
			m.styles.warning.Render("Discard unsaved changes?"),
			"Press y to discard or n to continue editing.")
		return strings.Join(lines, "\n")
	}
	if m.editor().form == nil {
		lines = append(lines, "No editable form is available.", "",
			m.styles.muted.Render("Esc close"))
		return strings.Join(lines, "\n")
	}
	form, note := m.editor().form.view(m.styles, max(24, m.width-2), m.formHeight()), ""
	if strings.Contains(ansi.Strip(form), secretPlaceholder) {
		note = "Secret values shown as " + secretPlaceholder + " remain unchanged."
	}
	lines = append(lines, form, "", note)
	if len(m.editor().hints) > 0 {
		lines = append(lines, "Hints: "+strings.Join(m.editor().hints, " | "))
	}
	return strings.Join(lines, "\n")
}
