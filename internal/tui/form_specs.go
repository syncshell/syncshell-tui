// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

type formTabSpec struct {
	name   string
	fields []fieldSpec
}

type formContext struct {
	myID           string
	devices        []syncthing.Device
	ignorePatterns []string
	includeIgnores bool
	themes         []string
	config         map[string]any
}

func formSpecs(
	editor editorState,
	document map[string]any,
	formCtx formContext,
) []formTabSpec {
	if editor.ignoreFolderID != "" {
		return []formTabSpec{{name: "Ignore Patterns", fields: []fieldSpec{{
			path: "ignore", label: "Ignore Patterns", kind: fieldMultiline,
			help: "Enter one ignore pattern per line.",
		}}}}
	}
	if editor.advanced {
		return advancedFormSpecs(document)
	}
	if editor.settings {
		return settingsFormSpecs(document, formCtx)
	}
	if editor.logLevels {
		keys := make([]string, 0, len(document))
		for key := range document {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		fields := make([]fieldSpec, 0, len(keys))
		for _, key := range keys {
			fields = append(fields, selectField(key, key,
				"DEBUG", "INFO", "WARN", "ERROR"))
		}
		return []formTabSpec{{name: "Facilities", fields: fields}}
	}
	if editor.resourceKind == syncthing.ResourceFolder ||
		editor.section == syncthing.SectionDefaultFolder {
		return folderFormSpecs(editor.section == syncthing.SectionDefaultFolder, formCtx)
	}
	if editor.resourceKind == syncthing.ResourceDevice ||
		editor.section == syncthing.SectionDefaultDevice {
		return deviceFormSpecs(editor.section == syncthing.SectionDefaultDevice,
			document, formCtx)
	}
	switch editor.section {
	case syncthing.SectionOptions:
		return optionFormSpecs()
	case syncthing.SectionGUI:
		return guiFormSpecs()
	case syncthing.SectionDefaultIgnores:
		return []formTabSpec{{name: "Patterns", fields: []fieldSpec{
			{path: "lines", label: "Ignore Patterns", kind: fieldMultiline,
				help: "Enter one ignore pattern per line."},
		}}}
	default:
		return []formTabSpec{{name: "Configuration", fields: scalarFields(document, "")}}
	}
}

func advancedFormSpecs(document map[string]any) []formTabSpec {
	tabs := []formTabSpec{
		{name: "GUI", fields: scalarObjectFields(document, "gui")},
		{name: "LDAP", fields: scalarObjectFields(document, "ldap")},
		{name: "Options", fields: scalarObjectFields(document, "options")},
	}
	for index, value := range anySlice(document["folders"]) {
		folder, _ := value.(map[string]any)
		name, _ := folder["label"].(string)
		if name == "" {
			name, _ = folder["id"].(string)
		}
		path := fmt.Sprintf("folders.%d", index)
		tabs = append(tabs, formTabSpec{
			name: "Folder: " + name, fields: scalarFields(folder, path),
		})
	}
	for index, value := range anySlice(document["devices"]) {
		device, _ := value.(map[string]any)
		name, _ := device["name"].(string)
		if name == "" {
			id, _ := device["deviceID"].(string)
			name = shortID(id)
		}
		path := fmt.Sprintf("devices.%d", index)
		tabs = append(tabs, formTabSpec{
			name: "Device: " + name, fields: scalarFields(device, path),
		})
	}
	defaults, _ := document["defaults"].(map[string]any)
	defaultFolder, _ := defaults["folder"].(map[string]any)
	defaultDevice, _ := defaults["device"].(map[string]any)
	defaultIgnores, _ := defaults["ignores"].(map[string]any)
	tabs = append(tabs,
		formTabSpec{name: "Default Folder", fields: scalarFields(defaultFolder, "defaults.folder")},
		formTabSpec{name: "Default Device", fields: scalarFields(defaultDevice, "defaults.device")},
		formTabSpec{name: "Default Ignores", fields: scalarFields(defaultIgnores, "defaults.ignores")},
	)
	return tabs
}

func scalarObjectFields(document map[string]any, key string) []fieldSpec {
	object, _ := document[key].(map[string]any)
	return scalarFields(object, key)
}

func settingsFormSpecs(document map[string]any, formCtx formContext) []formTabSpec {
	self := -1
	for index, value := range anySlice(document["devices"]) {
		device, _ := value.(map[string]any)
		if device["deviceID"] == formCtx.myID {
			self = index
			break
		}
	}
	general := []fieldSpec{
		numberField("options.minHomeDiskFree.value", "Minimum Free Disk Space"),
		selectField("options.minHomeDiskFree.unit", "Unit", "%", "kB", "MB", "GB", "TB"),
		numberField("options.urAccepted", "Anonymous Usage Reporting"),
	}
	if self >= 0 {
		general = append([]fieldSpec{
			textFieldSpec(fmt.Sprintf("devices.%d.name", self), "Device Name"),
		}, general...)
	}
	themeOptions := make([]fieldOption, 0, len(formCtx.themes)+1)
	seenThemes := make(map[string]bool)
	for _, theme := range append(formCtx.themes, fmt.Sprint(nestedValue(document, "gui", "theme"))) {
		if theme != "" && !seenThemes[theme] {
			seenThemes[theme] = true
			themeOptions = append(themeOptions, fieldOption{value: theme, label: theme})
		}
	}
	gui := []fieldSpec{
		textFieldSpec("gui.user", "GUI Authentication User"),
		{path: "gui.password", label: "GUI Authentication Password", kind: fieldPassword},
		textFieldSpec("gui.address", "GUI Listen Address"),
		boolField("gui.useTLS", "Use HTTPS for GUI"),
		textFieldSpec("gui.unixSocketPermissions", "Unix Socket Permissions"),
		boolField("options.startBrowser", "Start Browser"),
		{path: "gui.apiKey", label: "API Key", kind: fieldPassword},
	}
	if len(themeOptions) > 0 {
		gui = append(gui, optionField("gui.theme", "GUI Theme", themeOptions...))
	}
	connections := []fieldSpec{
		{path: "options.listenAddresses", label: "Sync Protocol Listen Addresses", kind: fieldList},
		boolField("options.globalAnnounceEnabled", "Global Discovery"),
		{path: "options.globalAnnounceServers", label: "Global Discovery Servers", kind: fieldList},
		boolField("options.localAnnounceEnabled", "Local Discovery"),
		boolField("options.natEnabled", "Enable NAT Traversal"),
		boolField("options.relaysEnabled", "Enable Relaying"),
		numberField("options.maxRecvKbps", "Incoming Rate Limit (KiB/s)"),
		numberField("options.maxSendKbps", "Outgoing Rate Limit (KiB/s)"),
		boolField("options.limitBandwidthInLan", "Limit Bandwidth in LAN"),
	}
	return []formTabSpec{
		{name: "General", fields: general},
		{name: "GUI", fields: gui},
		{name: "Connections", fields: connections},
		{name: "Ignored Devices", fields: ignoredDeviceFields(document)},
		{name: "Ignored Folders", fields: ignoredFolderFields(document)},
	}
}

func ignoredDeviceFields(document map[string]any) []fieldSpec {
	var fields []fieldSpec
	for _, value := range anySlice(document["remoteIgnoredDevices"]) {
		device, _ := value.(map[string]any)
		id, _ := device["deviceID"].(string)
		label, _ := device["name"].(string)
		if label == "" {
			label = shortID(id)
		}
		fields = append(fields, fieldSpec{
			label: label, kind: fieldIgnored, memberID: id,
			help: "Enter marks this device to be unignored when settings are saved.",
		})
	}
	return fields
}

func ignoredFolderFields(document map[string]any) []fieldSpec {
	var fields []fieldSpec
	for _, value := range anySlice(document["devices"]) {
		device, _ := value.(map[string]any)
		deviceID, _ := device["deviceID"].(string)
		deviceName, _ := device["name"].(string)
		if deviceName == "" {
			deviceName = shortID(deviceID)
		}
		for _, ignoredValue := range anySlice(device["ignoredFolders"]) {
			folder, _ := ignoredValue.(map[string]any)
			folderID, _ := folder["id"].(string)
			label, _ := folder["label"].(string)
			if label == "" {
				label = folderID
			}
			fields = append(fields, fieldSpec{
				label: label + " from " + deviceName, kind: fieldIgnored,
				memberID: deviceID, folderID: folderID,
				help: "Enter marks this folder to be unignored when settings are saved.",
			})
		}
	}
	return fields
}

func nestedValue(document map[string]any, parts ...string) any {
	var value any = document
	for _, part := range parts {
		object, _ := value.(map[string]any)
		value = object[part]
	}
	return value
}

func folderFormSpecs(defaults bool, formCtx formContext) []formTabSpec {
	tabs := []formTabSpec{
		{name: "General", fields: []fieldSpec{
			textFieldSpec("label", "Folder Label"),
			textFieldSpec("group", "Folder Group"),
			{path: "id", label: "Folder ID", kind: fieldText,
				help: "This identity must match on every sharing device."},
			{path: "path", label: "Folder Path", kind: fieldText,
				help: "Use the full path on this device."},
		}},
	}
	if !defaults {
		fields := make([]fieldSpec, 0, len(formCtx.devices))
		for _, device := range formCtx.devices {
			if device.DeviceID == formCtx.myID {
				continue
			}
			label := device.Name
			if label == "" {
				label = shortID(device.DeviceID)
			}
			fields = append(fields, fieldSpec{
				path:     "devices",
				label:    label,
				kind:     fieldMembership,
				memberID: device.DeviceID,
				help:     "Enter toggles sharing; e sets the encryption password of a shared device.",
			})
		}
		tabs = append(tabs, formTabSpec{name: "Sharing", fields: fields})
	}
	tabs = append(tabs, formTabSpec{name: "File Versioning", fields: []fieldSpec{
		optionField("versioning.type", "File Versioning",
			fieldOption{"", "No File Versioning"},
			fieldOption{"trashcan", "Trash Can"},
			fieldOption{"simple", "Simple"},
			fieldOption{"staggered", "Staggered"},
			fieldOption{"external", "External"}),
		{path: "versioning.fsPath", label: "Versions Path", kind: fieldText,
			showPath:   "versioning.type",
			showValues: []string{"trashcan", "simple", "staggered", "external"}},
		{path: "versioning.cleanupIntervalS", label: "Cleanup Interval",
			kind: fieldNumber, showPath: "versioning.type",
			showValues: []string{"trashcan", "simple", "staggered", "external"}},
		{path: "versioning.params.keep", label: "Keep Versions",
			kind: fieldNumericString, showPath: "versioning.type",
			showValues: []string{"simple"}},
		{path: "versioning.params.cleanoutDays", label: "Clean Out After (days)",
			kind: fieldNumericString, showPath: "versioning.type",
			showValues: []string{"trashcan", "simple"}},
		{path: "versioning.params.maxAge", label: "Maximum Age (days)",
			kind: fieldDays, showPath: "versioning.type",
			showValues: []string{"staggered"}},
		{path: "versioning.params.command", label: "External Versioning Command",
			kind: fieldText, showPath: "versioning.type",
			showValues: []string{"external"}},
	}})
	if formCtx.includeIgnores {
		values := make([]any, len(formCtx.ignorePatterns))
		for index, pattern := range formCtx.ignorePatterns {
			values[index] = pattern
		}
		tabs = append(tabs, formTabSpec{name: "Ignore Patterns", fields: []fieldSpec{{
			path: "__ignorePatterns", label: "Ignore Patterns", kind: fieldMultiline,
			external: true, value: values,
			help: "Enter one ignore pattern per line.",
		}}})
	}
	tabs = append(tabs, formTabSpec{name: "Advanced", fields: []fieldSpec{
		optionField("type", "Folder Type",
			fieldOption{"sendreceive", "Send & Receive"},
			fieldOption{"sendonly", "Send Only"},
			fieldOption{"receiveonly", "Receive Only"},
			fieldOption{"receiveencrypted", "Receive Encrypted"}),
		boolField("fsWatcherEnabled", "Watch for Changes"),
		numberField("rescanIntervalS", "Full Rescan Interval (s)"),
		boolField("ignorePerms", "Ignore Permissions"),
		boolField("blockIndexing", "Block Indexing"),
		selectField("order", "File Pull Order", "random", "alphabetic",
			"smallestFirst", "largestFirst", "oldestFirst", "newestFirst"),
		numberField("minDiskFree.value", "Minimum Free Disk Space"),
		selectField("minDiskFree.unit", "Free Space Unit", "%", "kB",
			"MB", "GB", "TB"),
		boolField("syncOwnership", "Sync Ownership"),
		boolField("sendOwnership", "Send Ownership"),
		boolField("syncXattrs", "Sync Extended Attributes"),
		boolField("sendXattrs", "Send Extended Attributes"),
		numberField("xattrFilter.maxSingleEntrySize", "Maximum Single Entry Size"),
		numberField("xattrFilter.maxTotalSize", "Maximum Total Size"),
	}})
	return tabs
}

func deviceFormSpecs(
	defaults bool,
	document map[string]any,
	formCtx formContext,
) []formTabSpec {
	tabs := []formTabSpec{
		{name: "General", fields: []fieldSpec{
			textFieldSpec("deviceID", "Device ID"),
			textFieldSpec("name", "Device Name"),
			textFieldSpec("group", "Device Group"),
		}},
	}
	if !defaults && formCtx.config != nil {
		deviceID, _ := document["deviceID"].(string)
		var fields []fieldSpec
		for _, value := range anySlice(formCtx.config["folders"]) {
			folder, _ := value.(map[string]any)
			folderID, _ := folder["id"].(string)
			label, _ := folder["label"].(string)
			if label == "" {
				label = folderID
			}
			selected, password := folderMemberState(folder, deviceID)
			fields = append(fields, fieldSpec{
				label: label, kind: fieldFolderMembership, external: true,
				memberID: deviceID, folderID: folderID,
				value: map[string]any{"selected": selected, "password": password},
				help:  "Enter toggles sharing; e sets the encryption password of a shared device.",
			})
		}
		tabs = append(tabs, formTabSpec{name: "Sharing", fields: fields})
	}
	tabs = append(tabs, formTabSpec{name: "Advanced", fields: []fieldSpec{
		{path: "addresses", label: "Addresses", kind: fieldList},
		optionField("compression", "Compression",
			fieldOption{"metadata", "Metadata Only"},
			fieldOption{"always", "All Data"},
			fieldOption{"never", "Off"}),
		boolField("introducer", "Introducer"),
		boolField("autoAcceptFolders", "Auto Accept"),
		boolField("untrusted", "Untrusted"),
		numberField("maxRecvKbps", "Incoming Rate Limit (KiB/s)"),
		numberField("maxSendKbps", "Outgoing Rate Limit (KiB/s)"),
		numberField("numConnections", "Number of Connections"),
	}})
	return tabs
}

func folderMemberState(folder map[string]any, deviceID string) (bool, string) {
	for _, value := range anySlice(folder["devices"]) {
		member, _ := value.(map[string]any)
		if member["deviceID"] == deviceID {
			password, _ := member["encryptionPassword"].(string)
			return true, password
		}
	}
	return false, ""
}

func optionFormSpecs() []formTabSpec {
	return []formTabSpec{
		{name: "General", fields: []fieldSpec{
			boolField("startBrowser", "Start Browser"),
			numberField("minHomeDiskFree.value", "Minimum Free Disk Space"),
			selectField("minHomeDiskFree.unit", "Free Space Unit", "%", "kB",
				"MB", "GB", "TB"),
			numberField("urAccepted", "Usage Reporting Version"),
		}},
		{name: "Connections", fields: []fieldSpec{
			{path: "listenAddresses", label: "Listen Addresses", kind: fieldList},
			boolField("globalAnnounceEnabled", "Global Discovery"),
			{path: "globalAnnounceServers", label: "Discovery Servers", kind: fieldList},
			boolField("localAnnounceEnabled", "Local Discovery"),
			boolField("natEnabled", "NAT Traversal"),
			boolField("relaysEnabled", "Relaying"),
			numberField("maxRecvKbps", "Incoming Rate Limit (KiB/s)"),
			numberField("maxSendKbps", "Outgoing Rate Limit (KiB/s)"),
			boolField("limitBandwidthInLan", "Limit Bandwidth in LAN"),
		}},
	}
}

func guiFormSpecs() []formTabSpec {
	return []formTabSpec{{name: "GUI", fields: []fieldSpec{
		textFieldSpec("user", "GUI Authentication User"),
		{path: "password", label: "GUI Authentication Password", kind: fieldPassword},
		textFieldSpec("address", "GUI Listen Address"),
		boolField("useTLS", "Use HTTPS for GUI"),
		textFieldSpec("unixSocketPermissions", "Unix Socket Permissions"),
		textFieldSpec("apiKey", "API Key"),
		textFieldSpec("theme", "GUI Theme"),
	}}}
}

func scalarFields(document map[string]any, prefix string) []fieldSpec {
	keys := make([]string, 0, len(document))
	for key := range document {
		if !strings.HasPrefix(key, "_") {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	var fields []fieldSpec
	for _, key := range keys {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		switch value := document[key].(type) {
		case bool:
			fields = append(fields, boolField(path, titleCase(key)))
		case float64:
			fields = append(fields, numberField(path, titleCase(key)))
		case string:
			kind := fieldText
			if secretKey(key) {
				kind = fieldPassword
			}
			fields = append(fields, fieldSpec{path: path, label: titleCase(key), kind: kind})
		case []any:
			if scalarList(value) {
				fields = append(fields, fieldSpec{path: path, label: titleCase(key), kind: fieldList})
			}
		case map[string]any:
			fields = append(fields, scalarFields(value, path)...)
		}
	}
	return fields
}

func scalarList(values []any) bool {
	for _, value := range values {
		switch value.(type) {
		case string, float64:
		default:
			return false
		}
	}
	return true
}
