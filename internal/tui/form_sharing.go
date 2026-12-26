// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"encoding/json"
	"errors"
	"reflect"
)

// folderShare is one folder whose entry for the edited device changes. A nil
// entry means the device is not a member.
type folderShare struct {
	folderID string
	before   map[string]any
	after    map[string]any
}

// folderShareChanges lists the folders whose membership entry for deviceID
// differs between two complete configuration documents.
func folderShareChanges(baseline, updated json.RawMessage, deviceID string) ([]folderShare, error) {
	before, err := folderEntries(baseline, deviceID)
	if err != nil {
		return nil, err
	}
	after, err := folderEntries(updated, deviceID)
	if err != nil {
		return nil, err
	}
	var shares []folderShare
	for _, folderID := range after.order {
		if !reflect.DeepEqual(before.entries[folderID], after.entries[folderID]) {
			shares = append(shares, folderShare{
				folderID: folderID,
				before:   before.entries[folderID],
				after:    after.entries[folderID],
			})
		}
	}
	return shares, nil
}

type deviceEntries struct {
	order   []string
	entries map[string]map[string]any
}

func folderEntries(document json.RawMessage, deviceID string) (deviceEntries, error) {
	var config map[string]any
	if err := json.Unmarshal(document, &config); err != nil || config == nil {
		return deviceEntries{}, errors.New("configuration must be a JSON object")
	}
	result := deviceEntries{entries: make(map[string]map[string]any)}
	for _, value := range anySlice(config["folders"]) {
		folder, _ := value.(map[string]any)
		folderID, _ := folder["id"].(string)
		result.order = append(result.order, folderID)
		result.entries[folderID] = memberEntry(folder, deviceID)
	}
	return result, nil
}

func memberEntry(folder map[string]any, deviceID string) map[string]any {
	for _, value := range anySlice(folder["devices"]) {
		member, _ := value.(map[string]any)
		if member["deviceID"] == deviceID {
			return member
		}
	}
	return nil
}

// withMemberEntry replaces, adds, or removes deviceID's entry in place so the
// order of other members is kept.
func withMemberEntry(folder map[string]any, deviceID string, entry map[string]any) {
	members := anySlice(folder["devices"])
	kept := make([]any, 0, len(members)+1)
	found := false
	for _, value := range members {
		member, _ := value.(map[string]any)
		if member["deviceID"] != deviceID {
			kept = append(kept, value)
			continue
		}
		found = true
		if entry != nil {
			kept = append(kept, entry)
		}
	}
	if !found && entry != nil {
		kept = append(kept, entry)
	}
	folder["devices"] = kept
}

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
		if field := fields[folderID]; field != nil {
			applySharingField(folder, deviceID, field)
		}
	}
}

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
