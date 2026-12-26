// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// secretState hides a secret's value: "[unchanged]" while it is the hidden
// saved one, "[changed]" once something else was typed.
func secretState(value string) string {
	if value == secretPlaceholder {
		return secretPlaceholder
	}
	return "[changed]"
}

func (f *formField) usesInput() bool {
	return f.spec.kind == fieldText || f.spec.kind == fieldPassword ||
		f.spec.kind == fieldNumber || f.spec.kind == fieldList ||
		f.spec.kind == fieldNumericString || f.spec.kind == fieldDays || f.membership()
}

// membership reports a sharing row, whose input holds the encryption password.
func (f *formField) membership() bool {
	return f.spec.kind == fieldMembership || f.spec.kind == fieldFolderMembership
}

func (f *formField) displayValue() string {
	switch f.spec.kind {
	case fieldBoolean:
		if f.boolValue {
			return "[x]"
		}
		return "[ ]"
	case fieldIgnored:
		if f.boolValue {
			return "[kept]"
		}
		return "[unignore on save]"
	case fieldSelect:
		if len(f.spec.options) == 0 {
			return ""
		}
		return "[" + f.spec.options[f.selectIndex].label + "]"
	case fieldPassword:
		if f.input.Value() == "" {
			return ""
		}
		return secretState(f.input.Value())
	case fieldMembership, fieldFolderMembership:
		selected := "[ ]"
		if f.boolValue {
			selected = "[x]"
		}
		if f.input.Value() != "" {
			return selected + "  password " + secretState(f.input.Value())
		}
		return selected
	case fieldMultiline:
		count := len(strings.Split(f.area.Value(), "\n"))
		if f.area.Value() == "" {
			count = 0
		}
		return fmt.Sprintf("%d patterns", count)
	default:
		return f.input.Value()
	}
}

func (f *formField) value() (any, error) {
	switch f.spec.kind {
	case fieldBoolean, fieldIgnored:
		return f.boolValue, nil
	case fieldSelect:
		if len(f.spec.options) == 0 {
			return "", nil
		}
		return f.spec.options[f.selectIndex].value, nil
	case fieldNumber:
		if strings.TrimSpace(f.input.Value()) == "" {
			return float64(0), nil
		}
		value, err := strconv.ParseFloat(strings.TrimSpace(f.input.Value()), 64)
		if err != nil {
			return nil, errors.New("enter a number")
		}
		return value, nil
	case fieldNumericString:
		value := strings.TrimSpace(f.input.Value())
		if _, err := strconv.ParseFloat(value, 64); err != nil {
			return nil, errors.New("enter a number")
		}
		return value, nil
	case fieldDays:
		value, err := strconv.ParseFloat(strings.TrimSpace(f.input.Value()), 64)
		if err != nil {
			return nil, errors.New("enter a number of days")
		}
		return strconv.FormatFloat(value*86400, 'f', -1, 64), nil
	case fieldList:
		parts := strings.FieldsFunc(f.input.Value(), func(character rune) bool {
			return character == ',' || character == '\n'
		})
		values := make([]any, 0, len(parts))
		for _, part := range parts {
			if value := strings.TrimSpace(part); value != "" {
				values = append(values, value)
			}
		}
		return values, nil
	case fieldMembership, fieldFolderMembership:
		return f.input.Value(), nil
	case fieldMultiline:
		if f.area.Value() == "" {
			return []any{}, nil
		}
		lines := strings.Split(strings.ReplaceAll(f.area.Value(), "\r\n", "\n"), "\n")
		values := make([]any, len(lines))
		for index, line := range lines {
			values[index] = line
		}
		return values, nil
	default:
		return f.input.Value(), nil
	}
}

func newFormField(spec fieldSpec, value any, present bool) *formField {
	input := textinput.New()
	input.Prompt = ""
	area := textarea.New()
	area.Prompt = ""
	area.ShowLineNumbers = true
	area.SetStyles(plainAreaStyles())
	field := &formField{spec: spec, input: input, area: area, present: present}
	switch spec.kind {
	case fieldBoolean:
		field.boolValue, _ = value.(bool)
	case fieldIgnored:
		field.boolValue = true
	case fieldSelect:
		text := fmt.Sprint(value)
		for index, option := range spec.options {
			if option.value == text {
				field.selectIndex = index
				break
			}
		}
	case fieldList:
		field.input.SetValue(listValue(value))
	case fieldMembership:
		for _, item := range anySlice(value) {
			member, _ := item.(map[string]any)
			if member["deviceID"] == spec.memberID {
				field.boolValue = true
				password, _ := member["encryptionPassword"].(string)
				field.input.SetValue(password)
				field.present = true
				break
			}
		}
	case fieldFolderMembership:
		state, _ := value.(map[string]any)
		field.boolValue, _ = state["selected"].(bool)
		password, _ := state["password"].(string)
		field.input.SetValue(password)
		field.present = true
	case fieldMultiline:
		field.area.SetValue(strings.ReplaceAll(listValueWith(value, "\n"), "\r\n", "\n"))
	case fieldNumber, fieldNumericString:
		if value != nil {
			field.input.SetValue(numberValue(value))
		}
	case fieldDays:
		if value != nil {
			seconds, err := strconv.ParseFloat(fmt.Sprint(value), 64)
			if err == nil {
				field.input.SetValue(strconv.FormatFloat(seconds/86400, 'f', -1, 64))
			}
		}
	default:
		field.initialText = field.input.Value()
		field.input.SetValue(fmt.Sprint(value))
	}
	if spec.kind == fieldMultiline {
		field.initialText = field.area.Value()
	} else {
		field.initialText = field.input.Value()
	}
	field.initialBool = field.boolValue
	return field
}

func (f *formField) externalDirty() bool {
	if !f.spec.external {
		return false
	}
	if f.spec.kind == fieldMultiline {
		return f.area.Value() != f.initialText
	}
	return f.input.Value() != f.initialText || f.boolValue != f.initialBool
}

func listValue(value any) string {
	return listValueWith(value, ", ")
}

func listValueWith(value any, separator string) string {
	items, _ := value.([]any)
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, fmt.Sprint(item))
	}
	return strings.Join(parts, separator)
}

func numberValue(value any) string {
	number, ok := value.(float64)
	if !ok {
		return fmt.Sprint(value)
	}
	return strconv.FormatFloat(number, 'f', -1, 64)
}

// enter hands a key or a paste to the field's input; text is what it types.
func (f *formField) enter(message tea.Msg, text string) (command tea.Cmd) {
	f.changed = true
	if f.spec.kind == fieldMultiline {
		f.area, command = f.area.Update(message)
		return command
	}
	before := f.input.Value()
	f.input, command = f.input.Update(message)
	if before == secretPlaceholder && f.input.Value() != before {
		// The placeholder only stands for the hidden value: the first input
		// replaces it wherever the cursor is, a deleting key clears it.
		f.input.SetValue(text)
	}
	return command
}

// plainAreaStyles drops the text area's own colors. They are made for a dark
// background: on a white terminal the line being typed was black on black.
func plainAreaStyles() textarea.Styles {
	styles := textarea.DefaultStyles(true)
	styles.Cursor.Color = lipgloss.NoColor{}
	faint := lipgloss.NewStyle().Faint(true)
	for _, state := range []*textarea.StyleState{&styles.Focused, &styles.Blurred} {
		*state = textarea.StyleState{LineNumber: faint, CursorLineNumber: lipgloss.NewStyle(), Placeholder: faint,
			Selection: lipgloss.NewStyle().Reverse(true)}
	}
	return styles
}

// focusArea starts editing a text area with its view on the cursor, where
// typing goes; the area scrolls to it only once it has seen a message.
func (f *formField) focusArea() tea.Cmd {
	cmd := f.area.Focus()
	f.area, _ = f.area.Update(nil)
	return cmd
}
