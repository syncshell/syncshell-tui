// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

func applyIgnoredFields(document map[string]any, tabs []formTab) {
	removedDevices := make(map[string]bool)
	removedFolders := make(map[string]map[string]bool)
	for _, tab := range tabs {
		for _, field := range tab.fields {
			if field.spec.kind != fieldIgnored || field.boolValue {
				continue
			}
			if field.spec.folderID == "" {
				removedDevices[field.spec.memberID] = true
				continue
			}
			if removedFolders[field.spec.memberID] == nil {
				removedFolders[field.spec.memberID] = make(map[string]bool)
			}
			removedFolders[field.spec.memberID][field.spec.folderID] = true
		}
	}
	if len(removedDevices) > 0 {
		document["remoteIgnoredDevices"] = filterObjects(
			anySlice(document["remoteIgnoredDevices"]), "deviceID", removedDevices)
	}
	if len(removedFolders) == 0 {
		return
	}
	for _, value := range anySlice(document["devices"]) {
		device, _ := value.(map[string]any)
		deviceID, _ := device["deviceID"].(string)
		removed := removedFolders[deviceID]
		if len(removed) > 0 {
			device["ignoredFolders"] = filterObjects(
				anySlice(device["ignoredFolders"]), "id", removed)
		}
	}
}

func filterObjects(values []any, key string, removed map[string]bool) []any {
	kept := make([]any, 0, len(values))
	for _, value := range values {
		object, _ := value.(map[string]any)
		identity, _ := object[key].(string)
		if !removed[identity] {
			kept = append(kept, value)
		}
	}
	return kept
}
