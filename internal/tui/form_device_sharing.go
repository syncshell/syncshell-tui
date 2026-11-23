// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"encoding/json"
	"errors"
)

func (f *formState) deviceConfigDocument(
	baseline json.RawMessage,
	deviceDocument json.RawMessage,
	deviceID string,
) (json.RawMessage, error) {
	masked, err := transformSecrets(baseline, nil)
	if err != nil {
		return nil, err
	}
	var config map[string]any
	if err := json.Unmarshal(masked, &config); err != nil || config == nil {
		return nil, errors.New("configuration must be a JSON object")
	}
	var device map[string]any
	if err := json.Unmarshal(deviceDocument, &device); err != nil || device == nil {
		return nil, errors.New("device configuration must be a JSON object")
	}
	applyDeviceFolderSharing(config, f.tabs, deviceID)
	devices := anySlice(config["devices"])
	replaced := false
	for index, value := range devices {
		candidate, _ := value.(map[string]any)
		if candidate["deviceID"] == deviceID {
			devices[index] = device
			replaced = true
			break
		}
	}
	if !replaced {
		devices = append(devices, device)
	}
	config["devices"] = devices
	updated, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	return restoreSecrets(updated, baseline)
}

func applyDeviceFolderSharing(config map[string]any, tabs []formTab, deviceID string) {
	fields := make(map[string]*formField)
	for _, tab := range tabs {
		for _, field := range tab.fields {
			if field.spec.kind == fieldFolderMembership {
				fields[field.spec.folderID] = field
			}
		}
	}
	for _, value := range anySlice(config["folders"]) {
		folder, _ := value.(map[string]any)
		folderID, _ := folder["id"].(string)
		field := fields[folderID]
		if field == nil {
			continue
		}
		members := anySlice(folder["devices"])
		kept := make([]any, 0, len(members)+1)
		found := false
		for _, memberValue := range members {
			member, _ := memberValue.(map[string]any)
			if member["deviceID"] != deviceID {
				kept = append(kept, memberValue)
				continue
			}
			found = true
			if field.boolValue {
				// An absent key stays absent so an untouched share is not a change.
				if _, present := member["encryptionPassword"]; present || field.input.Value() != "" {
					member["encryptionPassword"] = field.input.Value()
				}
				kept = append(kept, member)
			}
		}
		if field.boolValue && !found {
			kept = append(kept, map[string]any{
				"deviceID": deviceID, "encryptionPassword": field.input.Value(),
			})
		}
		folder["devices"] = kept
	}
}
