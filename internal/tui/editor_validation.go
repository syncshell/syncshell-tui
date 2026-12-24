// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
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
	if editor.fullConfig() {
		options, _ := object["options"].(map[string]any)
		if err := validateOptions(options); err != nil {
			return err
		}
		gui, _ := object["gui"].(map[string]any)
		return validateGUI(gui)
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
		return validateOptions(object)
	}
	if editor.section == syncthing.SectionGUI {
		return validateGUI(object)
	}
	return nil
}

func validateOptions(options map[string]any) error {
	for _, path := range [][]string{
		{"maxRecvKbps"}, {"maxSendKbps"}, {"minHomeDiskFree", "value"},
	} {
		if value, ok := numberAt(options, path...); ok && value < 0 {
			return fmt.Errorf("%s must be non-negative", strings.Join(path, "."))
		}
	}
	return nil
}

func (m Model) validateFolderFields(editor editorState, folder map[string]any) error {
	folderID := textField(folder, "id")
	if folderID == "" {
		return errors.New("folder id is required")
	}
	// The ID is what joins this folder to the offered one; under another ID
	// it is a new, empty folder that the other device is offered in turn.
	if offered := textField(editor.prefill, "id"); editor.add && offered != "" && folderID != offered {
		return fmt.Errorf("keep the folder id %q; it joins this folder to the one offered", offered)
	}
	if textField(folder, "path") == "" {
		return errors.New("folder path is required")
	}
	var before struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal(editor.baseline, &before)
	// An existing folder may hold another one; its other settings stay editable.
	if rawPath, _ := folder["path"].(string); editor.add || rawPath != before.Path {
		if err := m.checkFolderPath(editor, folderID, rawPath); err != nil {
			return err
		}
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
	if !untrusted || len(editor.configBaseline) > 0 {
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

func (m Model) validateDeviceConfigSharing(
	deviceID string,
	document json.RawMessage,
) error {
	var config map[string]any
	if err := json.Unmarshal(document, &config); err != nil {
		return err
	}
	var untrusted bool
	for _, value := range anySlice(config["devices"]) {
		device, _ := value.(map[string]any)
		if device["deviceID"] == deviceID {
			untrusted, _ = device["untrusted"].(bool)
			break
		}
	}
	for _, value := range anySlice(config["folders"]) {
		folder, _ := value.(map[string]any)
		if textField(folder, "type") == "receiveencrypted" {
			continue
		}
		folderID := textField(folder, "id")
		for _, memberValue := range anySlice(folder["devices"]) {
			member, _ := memberValue.(map[string]any)
			if member["deviceID"] != deviceID {
				continue
			}
			if (untrusted || m.requiresEncryption(folderID, deviceID)) &&
				textField(member, "encryptionPassword") == "" {
				return fmt.Errorf("encryption password is required for folder %s", folderID)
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
		raw, present := params[check.key]
		if !present {
			continue // Syncthing uses its default for a parameter left out
		}
		value, ok := numericValue(raw)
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

// checkFolderPath is the one rule for where a folder syncs: a full path, and
// neither the default folder path nor another folder's directory, nor a
// directory above one of them. Sharing such a directory sends files to
// devices that were never meant to get them, and Syncthing would take a path
// that is not full and never find it.
func (m Model) checkFolderPath(editor editorState, folderID, value string) error {
	if !fullPath(cleanPath(value)) {
		return errors.New("enter the full path of the directory")
	}
	if editor.add && editor.defaultPath != "" && m.holds(value, editor.defaultPath) {
		return fmt.Errorf("new folders go into %s; add the folder's own directory to it", editor.defaultPath)
	}
	for _, configured := range m.snapshot.Config.Folders {
		if configured.ID != folderID && m.holds(value, configured.Path) {
			return fmt.Errorf("%q syncs this directory or one inside it", folderName(configured))
		}
	}
	return nil
}

// holds reports whether directory is inner or above it, with "~" as the
// daemon's home. Spaces at the end stay, as they are part of a name.
func (m Model) holds(directory, inner string) bool {
	full := func(value string) string {
		value = cleanPath(value)
		if home := m.snapshot.System.Tilde; home != "" && (value == "~" || strings.HasPrefix(value, "~/")) {
			return cleanPath(home + value[1:])
		}
		return value
	}
	directory, inner = full(directory), full(inner)
	return directory == inner || strings.HasPrefix(inner, strings.TrimSuffix(directory, "/")+"/")
}

// cleanPath compares paths of any daemon system: one separator, no "." or
// ".." steps. "~/.." becomes "." and so is not a full path.
func cleanPath(value string) string {
	return path.Clean(strings.ReplaceAll(value, `\`, "/"))
}

// fullPath reports a path that names one directory wherever the daemon runs:
// from the root, the home ("~"), a drive or a network share.
func fullPath(value string) bool {
	switch {
	case strings.HasPrefix(value, "/"), value == "~", strings.HasPrefix(value, "~/"):
		return true
	case len(value) >= 3 && value[1] == ':' && value[2] == '/' && unicode.IsLetter(rune(value[0])):
		return true
	}
	return false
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
