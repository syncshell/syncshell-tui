// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import "charm.land/bubbles/v2/key"

type contextualKeys []key.Binding

func (k contextualKeys) ShortHelp() []key.Binding { return k }

func (k contextualKeys) FullHelp() [][]key.Binding { return [][]key.Binding{k} }

func footerKeys(tab int, narrow bool) contextualKeys {
	bindings := contextualKeys{
		binding("?", "help"),
		binding("1/2/3", "tabs"),
	}
	switch tab {
	case overviewTab:
		bindings = append(bindings,
			binding("tab", "focus"), binding("j/k", "select"),
			binding("a", "actions"), binding("p", "pause"), binding("s", "scan"))
	case conflictsTab:
		bindings = append(bindings,
			binding("/", "filter"), binding("j/k", "select"),
			binding("r", "refresh"), binding("s/S", "scan one/all"))
	case notificationsTab:
		bindings = append(bindings,
			binding("j/k", "select"), binding("enter", "actions"))
	}
	bindings = append(bindings, binding("g", "global"))
	if !narrow {
		bindings = append(bindings, binding("q", "quit"))
	}
	return bindings
}

func binding(keys, description string) key.Binding {
	return key.NewBinding(key.WithKeys(keys), key.WithHelp(keys, description))
}
