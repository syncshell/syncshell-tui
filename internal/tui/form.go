// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

type fieldKind uint8

const (
	fieldText fieldKind = iota
	fieldPassword
	fieldNumber
	fieldBoolean
	fieldSelect
	fieldList
	fieldMultiline
	fieldNumericString
	fieldDays
	fieldMembership
	fieldIgnored
	fieldFolderMembership
)

type fieldOption struct {
	value string
	label string
}

type fieldSpec struct {
	path       string
	label      string
	kind       fieldKind
	options    []fieldOption
	help       string
	showPath   string
	showValues []string
	memberID   string
	external   bool
	value      any
	folderID   string
}

type formField struct {
	spec        fieldSpec
	input       textinput.Model
	area        textarea.Model
	boolValue   bool
	selectIndex int
	present     bool
	changed     bool
	initialText string
	initialBool bool
}

type formTab struct {
	name   string
	fields []*formField
}

type formState struct {
	tabs     []formTab
	tab      int
	selected int
	editing  bool
	baseline map[string]any
	initial  json.RawMessage
}

func newDocumentForm(
	editor editorState,
	document json.RawMessage,
	formCtx formContext,
) (*formState, error) {
	masked, err := transformSecrets(document, nil)
	if err != nil {
		return nil, err
	}
	var baseline map[string]any
	if err := json.Unmarshal(masked, &baseline); err != nil || baseline == nil {
		return nil, errors.New("configuration must be a JSON object")
	}
	tabs := formSpecs(editor, baseline, formCtx)
	form := &formState{baseline: baseline, initial: append(json.RawMessage(nil), masked...)}
	for _, tab := range tabs {
		fields := make([]*formField, 0, len(tab.fields))
		for _, spec := range tab.fields {
			value, present := valueAtPath(baseline, spec.path)
			if spec.external {
				value, present = spec.value, true
			}
			fields = append(fields, newFormField(spec, value, present))
		}
		form.tabs = append(form.tabs, formTab{name: tab.name, fields: fields})
	}
	if len(form.tabs) == 0 {
		return nil, errors.New("configuration has no editable fields")
	}
	return form, nil
}

func (f *formState) view(styles styleSet, width, height int) string {
	fields := f.activeFields()
	visible, start := f.visibleFields(height)
	above, below := "", ""
	if start > 0 {
		above = styles.muted.Render("  ...")
	}
	if start+len(visible) < len(fields) {
		below = styles.muted.Render("  ...")
	}
	lines := []string{f.tabView(styles, width), above}
	if len(fields) == 0 {
		lines = append(lines, styles.muted.Render(" No editable fields"))
	}
	for index, field := range visible {
		index += start
		if index == f.selected && f.editing && field.spec.kind == fieldMultiline {
			lines = append(lines,
				" "+styles.accent.Render("▸")+" "+field.spec.label,
				field.area.View())
			continue
		}
		value := field.displayValue()
		if index == f.selected && f.editing && field.usesInput() {
			value = field.input.View()
			if field.membership() {
				value = "[x]  password " + value
			}
		}
		left := "  " + styles.info.Render(field.spec.label)
		line := edgeCell(left, value+" ", width)
		if index == f.selected {
			line = " " + styles.accent.Render("▸") + strings.TrimPrefix(line, " ")
		}
		lines = append(lines, line)
	}
	lines = append(lines, below)
	if len(fields) > 0 && fields[f.selected].spec.help != "" {
		lines = append(lines, styles.muted.Render(
			fitCell(" "+fields[f.selected].spec.help, width)))
	}
	return fillBlock(strings.Join(lines, "\n"), width, height)
}

// visibleFields are the fields that fit into height, around the selected one,
// and the index of the first. The tabs, a line above and one below take three
// rows, the help of the selected field one more.
func (f *formState) visibleFields(height int) ([]*formField, int) {
	fields := f.activeFields()
	rows := height - 3
	if f.selected < len(fields) && fields[f.selected].spec.help != "" {
		rows--
	} else if len(fields) == rows+1 {
		rows++ // all fit, so the line below is not needed
	}
	return visibleSlice(fields, f.selected, max(1, rows))
}

func (f *formState) tabView(styles styleSet, width int) string {
	indices := f.visibleTabIndices()
	parts := make([]string, 0, len(indices))
	for _, index := range indices {
		tab := f.tabs[index]
		label := " " + tab.name + " "
		if index == f.tab {
			parts = append(parts, styles.activeTab.Render(label))
		} else {
			parts = append(parts, styles.strong(styles.muted).Render(label))
		}
	}
	if len(f.tabs) > 5 {
		parts[0] = styles.muted.Render("<") + parts[0]
		parts[len(parts)-1] += styles.muted.Render(">")
	}
	return fitCell(strings.Join(parts, styles.separator.Render("│")), width)
}

func (f *formState) visibleTabIndices() []int {
	indices := make([]int, len(f.tabs))
	for index := range f.tabs {
		indices[index] = index
	}
	if len(indices) > 5 {
		return []int{
			wrapIndex(f.tab-1, len(f.tabs)),
			f.tab,
			wrapIndex(f.tab+1, len(f.tabs)),
		}
	}
	return indices
}

func (f *formState) activeFields() []*formField {
	if len(f.tabs) == 0 {
		return nil
	}
	fields := f.tabs[f.tab].fields
	visible := make([]*formField, 0, len(fields))
	for _, field := range fields {
		if f.fieldVisible(field.spec) {
			visible = append(visible, field)
		}
	}
	return visible
}

func (f *formState) fieldVisible(spec fieldSpec) bool {
	if spec.showPath == "" {
		return true
	}
	value := fmt.Sprint(f.currentValue(spec.showPath))
	return slices.Contains(spec.showValues, value)
}

func (f *formState) currentValue(path string) any {
	for _, tab := range f.tabs {
		for _, field := range tab.fields {
			if field.spec.external {
				continue
			}
			if field.spec.path != path {
				continue
			}
			value, err := field.value()
			if err == nil {
				return value
			}
		}
	}
	value, _ := valueAtPath(f.baseline, path)
	return value
}

func (f *formState) inputFocused() bool {
	fields := f.activeFields()
	if !f.editing || f.selected < 0 || f.selected >= len(fields) {
		return false
	}
	field := fields[f.selected]
	return field.input.Focused() || field.area.Focused()
}

func (f *formState) footerHints() []footerHint {
	fields := f.activeFields()
	var field *formField
	if f.selected >= 0 && f.selected < len(fields) {
		field = fields[f.selected]
	}
	if f.editing && field != nil {
		switch field.spec.kind {
		case fieldMultiline:
			return []footerHint{{"esc", "done", 0}, {"ctrl-s", "save", 0}}
		case fieldSelect:
			return []footerHint{{"h/l", "choose", 0}, {"enter/esc", "done", 0}, {"ctrl-s", "save", 0}}
		default:
			return []footerHint{{"enter/esc", "done", 0}, {"ctrl-s", "save", 0}}
		}
	}
	hints := []footerHint{
		{"h/l", "tabs", 2}, {"j/k", "fields", 3}, {"enter", "edit", 0},
	}
	if field != nil && field.membership() && field.boolValue {
		hints = append(hints, footerHint{"e", "password", 0})
	}
	return append(hints, footerHint{"ctrl-s", "save", 0}, footerHint{"esc", "close", 0})
}

func (f *formState) update(message tea.KeyPressMsg) tea.Cmd {
	fields := f.activeFields()
	if len(fields) == 0 {
		switch message.String() {
		case "left", "h":
			f.moveTab(-1)
		case "right", "l":
			f.moveTab(1)
		}
		return nil
	}
	f.selected = max(0, min(f.selected, len(fields)-1))
	field := fields[f.selected]
	value := message.String()
	if f.editing {
		return f.updateEditing(field, message)
	}
	switch value {
	case "up", "k":
		f.selected = wrapIndex(f.selected-1, len(fields))
	case "down", "j":
		f.selected = wrapIndex(f.selected+1, len(fields))
	case "left", "h":
		f.moveTab(-1)
	case "right", "l":
		f.moveTab(1)
	case "enter":
		return f.activate(field)
	case "e":
		if field.membership() && field.boolValue {
			f.editing = true
			return field.input.Focus()
		}
	}
	return nil
}

// activate answers enter or a click: it toggles a field or starts editing it.
func (f *formState) activate(field *formField) tea.Cmd {
	switch field.spec.kind {
	case fieldBoolean, fieldIgnored, fieldMembership, fieldFolderMembership:
		field.boolValue = !field.boolValue
		field.changed = true
	case fieldSelect:
		f.editing = true
	default:
		f.editing = true
		if field.spec.kind == fieldMultiline {
			return field.focusArea()
		}
		return field.input.Focus()
	}
	return nil
}

// paste puts text into the field being edited.
func (f *formState) paste(message tea.PasteMsg) tea.Cmd {
	field := f.activeFields()[f.selected]
	if field.spec.kind != fieldMultiline {
		message = oneLine(message)
	}
	return field.enter(message, message.Content)
}

// updateEditing routes a key to the one field being edited.
func (f *formState) updateEditing(field *formField, message tea.KeyPressMsg) tea.Cmd {
	value := message.String()
	switch {
	case field.spec.kind == fieldMultiline:
		if value == "esc" {
			field.area.Blur()
			f.editing = false
			return nil
		}
		return field.enter(message, "")
	case field.usesInput():
		if value == "esc" || value == "enter" {
			field.input.Blur()
			f.editing = false
			return nil
		}
		return field.enter(message, message.Text)
	case field.spec.kind == fieldSelect:
		switch value {
		case "left", "h":
			field.selectIndex = wrapIndex(field.selectIndex-1, len(field.spec.options))
			field.changed = true
			f.applyDependencies(field)
		case "right", "l":
			field.selectIndex = wrapIndex(field.selectIndex+1, len(field.spec.options))
			field.changed = true
			f.applyDependencies(field)
		case "esc", "enter":
			f.editing = false
		}
	}
	return nil
}

func (f *formState) applyDependencies(changed *formField) {
	if changed.spec.path != "versioning.type" {
		return
	}
	typeName := fmt.Sprint(f.currentValue("versioning.type"))
	defaults := map[string]string{
		"versioning.fsPath":           "",
		"versioning.cleanupIntervalS": "3600",
	}
	switch typeName {
	case "simple":
		defaults["versioning.params.keep"] = "5"
		defaults["versioning.params.cleanoutDays"] = "0"
	case "trashcan":
		defaults["versioning.params.cleanoutDays"] = "0"
	case "staggered":
		defaults["versioning.params.maxAge"] = "365"
	case "external":
		defaults["versioning.params.command"] = ""
	}
	for _, tab := range f.tabs {
		for _, field := range tab.fields {
			value, ok := defaults[field.spec.path]
			if !ok || field.present || field.changed {
				continue
			}
			field.input.SetValue(value)
			field.changed = true
		}
	}
}

func (f *formState) moveTab(delta int) {
	f.tab = wrapIndex(f.tab+delta, len(f.tabs))
	f.selected = 0
	f.editing = false
}

// selectTab opens the tab of that name, if there is one.
func (f *formState) selectTab(name string) {
	for index, tab := range f.tabs {
		if tab.name == name {
			f.tab = index
			f.selected = 0
			return
		}
	}
}

// resize fits the fields into the form's width and height; a text area gets
// the rows left after the tabs, its label and the help line.
func (f *formState) resize(width, height int) {
	for _, tab := range f.tabs {
		for _, field := range tab.fields {
			field.input.SetWidth(max(12, width/2))
			field.area.SetWidth(max(24, width-2))
			field.area.SetHeight(max(3, height-5))
		}
	}
}

func (f *formState) document() (json.RawMessage, error) {
	encoded, err := json.Marshal(f.baseline)
	if err != nil {
		return nil, err
	}
	var document map[string]any
	if err := json.Unmarshal(encoded, &document); err != nil {
		return nil, err
	}
	for _, tab := range f.tabs {
		for _, field := range tab.fields {
			if field.spec.external {
				continue
			}
			if !field.present && !field.changed {
				continue
			}
			if field.spec.kind == fieldMembership || field.spec.kind == fieldIgnored {
				continue
			}
			value, err := field.value()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", field.spec.label, err)
			}
			setValueAtPath(document, field.spec.path, value)
		}
	}
	applyMembershipFields(document, f.tabs)
	applyIgnoredFields(document, f.tabs)
	return json.Marshal(document)
}

func (f *formState) dirty() bool {
	for _, tab := range f.tabs {
		for _, field := range tab.fields {
			if field.spec.external && field.externalDirty() {
				return true
			}
		}
	}
	document, err := f.document()
	return err != nil || !sameJSON(document, f.initial)
}

func (f *formState) multilineValue(path string) ([]string, bool) {
	for _, tab := range f.tabs {
		for _, field := range tab.fields {
			if field.spec.path != path || field.spec.kind != fieldMultiline {
				continue
			}
			if field.area.Value() == "" {
				return nil, field.externalDirty()
			}
			return strings.Split(field.area.Value(), "\n"), field.externalDirty()
		}
	}
	return nil, false
}

func textFieldSpec(path, label string) fieldSpec {
	return fieldSpec{path: path, label: label, kind: fieldText}
}

func numberField(path, label string) fieldSpec {
	return fieldSpec{path: path, label: label, kind: fieldNumber}
}

func boolField(path, label string) fieldSpec {
	return fieldSpec{path: path, label: label, kind: fieldBoolean}
}

func selectField(path, label string, values ...string) fieldSpec {
	options := make([]fieldOption, 0, len(values))
	for _, value := range values {
		options = append(options, fieldOption{value: value, label: titleCase(value)})
	}
	return fieldSpec{path: path, label: label, kind: fieldSelect, options: options}
}

func optionField(path, label string, options ...fieldOption) fieldSpec {
	return fieldSpec{path: path, label: label, kind: fieldSelect, options: options}
}
