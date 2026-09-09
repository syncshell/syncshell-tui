// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
)

var unixPermissions = regexp.MustCompile(`^0?[0-7]{0,3}$`)

type numericCheck struct {
	key     string
	minimum float64
}

func (m Model) validateEditorFields(editor editorState, document json.RawMessage) error {
	if editor.ignoreFolderID != "" {
		return nil
	}
	var object map[string]any
	if err := json.Unmarshal(document, &object); err != nil || object == nil {
		return errors.New("configuration must be a JSON object")
	}
	if editor.resourceKind == syncthing.ResourceFolder {
		if err := m.validateFolderFields(editor, object); err != nil {
			return err
		}
	}
	if editor.resourceKind == syncthing.ResourceDevice {
		if err := m.validateDeviceFields(editor, object); err != nil {
			return err
		}
	}
	if editor.section == syncthing.SectionOptions {
		for _, path := range [][]string{{"maxRecvKbps"}, {"maxSendKbps"}, {"minHomeDiskFree", "value"}} {
			if value, ok := numberAt(object, path...); ok && value < 0 {
				return fmt.Errorf("%s must be non-negative", strings.Join(path, "."))
			}
		}
	}
	if editor.section == syncthing.SectionGUI {
		return validateGUI(object)
	}
	return nil
}

func (m Model) validateFolderFields(editor editorState, folder map[string]any) error {
	folderID := textField(folder, "id")
	if folderID == "" {
		return errors.New("folder id is required")
	}
	if textField(folder, "path") == "" {
		return errors.New("folder path is required")
	}
	if editor.add {
		for _, configured := range m.snapshot.Config.Folders {
			if configured.ID == folderID {
				return errors.New("folder id must be unique")
			}
		}
	}
	for _, path := range [][]string{
		{"rescanIntervalS"}, {"minDiskFree", "value"},
		{"xattrFilter", "maxSingleEntrySize"}, {"xattrFilter", "maxTotalSize"},
		{"versioning", "cleanupIntervalS"},
	} {
		if value, ok := numberAt(folder, path...); ok && value < 0 {
			return fmt.Errorf("%s must be non-negative", strings.Join(path, "."))
		}
	}
	if err := validateVersioning(folder); err != nil {
		return err
	}
	if textField(folder, "type") == "receiveencrypted" {
		return nil
	}
	for _, value := range anySlice(folder["devices"]) {
		member, _ := value.(map[string]any)
		deviceID := textField(member, "deviceID")
		if m.requiresEncryption(folderID, deviceID) &&
			textField(member, "encryptionPassword") == "" {
			return fmt.Errorf("encryption password is required for device %s", deviceID)
		}
	}
	return nil
}

func (m Model) validateDeviceFields(editor editorState, device map[string]any) error {
	deviceID := textField(device, "deviceID")
	if editor.add {
		for _, configured := range m.snapshot.Config.Devices {
			if configured.DeviceID == deviceID {
				return errors.New("device id is already configured")
			}
		}
	}
	for _, key := range []string{"maxRecvKbps", "maxSendKbps", "numConnections"} {
		if value, ok := numberAt(device, key); ok && value < 0 {
			return fmt.Errorf("%s must be non-negative", key)
		}
	}
	untrusted, _ := device["untrusted"].(bool)
	if !untrusted {
		return nil
	}
	for _, folder := range m.snapshot.Config.Folders {
		if folder.Type == "receiveencrypted" {
			continue
		}
		for _, member := range folder.Devices {
			if member.DeviceID == deviceID && strings.TrimSpace(member.EncryptionPassword) == "" {
				return fmt.Errorf("set an encryption password in folder %s before marking this device untrusted",
					folder.ID)
			}
		}
	}
	return nil
}

func validateVersioning(folder map[string]any) error {
	versioning, _ := folder["versioning"].(map[string]any)
	typeName := textField(versioning, "type")
	params, _ := versioning["params"].(map[string]any)
	if typeName == "external" && textField(params, "command") == "" {
		return errors.New("external versioning command is required")
	}
	var checks []numericCheck
	switch typeName {
	case "simple":
		checks = []numericCheck{{"keep", 1}, {"cleanoutDays", 0}}
	case "trashcan":
		checks = []numericCheck{{"cleanoutDays", 0}}
	case "staggered":
		checks = []numericCheck{{"maxAge", 0}}
	}
	for _, check := range checks {
		value, ok := numericValue(params[check.key])
		if !ok || value < check.minimum {
			return fmt.Errorf("versioning %s must be at least %g", check.key, check.minimum)
		}
	}
	return nil
}

func (m Model) requiresEncryption(folderID, deviceID string) bool {
	for _, device := range m.snapshot.Config.Devices {
		if device.DeviceID == deviceID && device.Untrusted {
			return true
		}
	}
	offer := m.snapshot.PendingFolders[folderID].OfferedBy[deviceID]
	return offer.RemoteEncrypted
}

func numericValue(value any) (float64, bool) {
	switch value := value.(type) {
	case float64:
		return value, true
	case string:
		number, err := strconv.ParseFloat(value, 64)
		return number, err == nil && strings.TrimSpace(value) != ""
	default:
		return 0, false
	}
}

func anySlice(value any) []any {
	items, _ := value.([]any)
	return items
}

func validateGUI(gui map[string]any) error {
	address := textField(gui, "address")
	if address == "" {
		return errors.New("GUI address is required")
	}
	if strings.HasPrefix(address, "/") || strings.HasPrefix(address, "unix://") ||
		strings.HasPrefix(address, "unixs://") {
		permissions := textField(gui, "unixSocketPermissions")
		if !unixPermissions.MatchString(permissions) {
			return errors.New("unix socket permissions must contain up to four octal digits")
		}
		return nil
	}
	parsed := address
	if strings.Contains(parsed, "://") {
		value, err := url.Parse(parsed)
		if err != nil || value.Host == "" {
			return errors.New("GUI address is invalid")
		}
		parsed = value.Host
	}
	_, portText, err := net.SplitHostPort(parsed)
	if err != nil {
		return errors.New("GUI address must include a port")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1024 || port > 65535 {
		return errors.New("GUI port must be between 1024 and 65535")
	}
	return nil
}

func textField(object map[string]any, key string) string {
	value, _ := object[key].(string)
	return strings.TrimSpace(value)
}

func numberAt(object map[string]any, path ...string) (float64, bool) {
	var current any = object
	for _, key := range path {
		mapping, ok := current.(map[string]any)
		if !ok {
			return 0, false
		}
		current, ok = mapping[key]
		if !ok {
			return 0, false
		}
	}
	value, ok := current.(float64)
	return value, ok
}
