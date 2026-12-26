// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

// applyMembershipFields shares a folder with the devices ticked in its form.
func applyMembershipFields(folder map[string]any, tabs []formTab) {
	for _, tab := range tabs {
		for _, field := range tab.fields {
			if field.spec.kind == fieldMembership {
				applySharingField(folder, field.spec.memberID, field)
			}
		}
	}
}

// applySharingField puts what a sharing field says into the device's entry in
// folder: none where it is not ticked.
func applySharingField(folder map[string]any, deviceID string, field *formField) {
	entry, password := memberEntry(folder, deviceID), field.input.Value()
	switch {
	case !field.boolValue:
		entry = nil
	case entry == nil:
		entry = map[string]any{"deviceID": deviceID, "encryptionPassword": password}
	default:
		// An absent key stays absent so an untouched share is not a change.
		if _, present := entry["encryptionPassword"]; present || password != "" {
			entry["encryptionPassword"] = password
		}
	}
	withMemberEntry(folder, deviceID, entry)
}
