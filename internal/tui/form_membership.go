// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

func applyMembershipFields(document map[string]any, tabs []formTab) {
	fields := make(map[string]*formField)
	var ordered []*formField
	for _, tab := range tabs {
		for _, field := range tab.fields {
			if field.spec.kind == fieldMembership {
				fields[field.spec.memberID] = field
				ordered = append(ordered, field)
			}
		}
	}
	if len(fields) == 0 {
		return
	}
	members := anySlice(document["devices"])
	kept := make([]any, 0, len(members)+len(fields))
	handled := make(map[string]bool, len(fields))
	for _, value := range members {
		member, _ := value.(map[string]any)
		id, _ := member["deviceID"].(string)
		field, managed := fields[id]
		if !managed {
			kept = append(kept, value)
			continue
		}
		handled[id] = true
		if !field.boolValue {
			continue
		}
		// An absent key stays absent so an untouched share is not a change.
		if _, present := member["encryptionPassword"]; present || field.input.Value() != "" {
			member["encryptionPassword"] = field.input.Value()
		}
		kept = append(kept, member)
	}
	for _, field := range ordered {
		id := field.spec.memberID
		if handled[id] || !field.boolValue {
			continue
		}
		kept = append(kept, map[string]any{
			"deviceID": id, "encryptionPassword": field.input.Value(),
		})
	}
	document["devices"] = kept
}
