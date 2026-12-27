// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func (m Model) dispatchNoticeAction(kind actionKind) (Model, tea.Cmd) {
	item, selected := m.selectedNotice()
	switch kind {
	case actionNoticeSettings:
		tab := "GUI"
		if selected && item.id == "channelNotification" {
			tab = "General"
		}
		return m.openSettingsEditor(tab)
	case actionNoticeRestart:
		return m.askConfirmation(actionRestart), nil
	}
	if !selected {
		return m, nil
	}
	switch kind {
	case actionNoticeAddDevice:
		return m.openNewResourceEditor(syncthing.ResourceDevice, map[string]any{
			"deviceID": item.deviceID, "name": item.device.Name,
			"addresses": []string{"dynamic"},
		})
	case actionNoticeAddFolder:
		prefill := map[string]any{"id": item.folderID, "label": item.offer.Label}
		if item.offer.ReceiveEncrypted {
			prefill["type"] = "receiveencrypted"
		}
		updated, command := m.openNewResourceEditor(syncthing.ResourceFolder, prefill)
		updated.editor().shareDeviceID = item.deviceID
		return updated, command
	case actionNoticeShare:
		if item.offer.RemoteEncrypted {
			updated, command := m.openResourceEditor(syncthing.ResourceFolder, item.folderID)
			updated.editor().shareDeviceID = item.deviceID
			return updated, command
		}
		return m.startWrite(operationMsg{name: "share folder"}, func(ctx context.Context) error {
			return m.client.ShareFolder(ctx, item.folderID, item.deviceID)
		})
	case actionNoticeIgnore:
		return m.startWrite(operationMsg{name: "ignore offer"}, func(ctx context.Context) error {
			return m.client.IgnorePending(ctx, item.deviceID, item.folderID,
				item.device.Name, item.device.Address, item.offer.Label)
		})
	case actionNoticeDismiss:
		return m.startWrite(operationMsg{name: "dismiss offer"}, func(ctx context.Context) error {
			return m.client.DismissPending(ctx, item.deviceID, item.folderID)
		})
	case actionNoticeAcknowledge:
		if item.id == "errors" {
			return m.startWrite(operationMsg{name: "clear errors"}, m.client.ClearErrors)
		}
		return m.startWrite(operationMsg{name: "acknowledge notice"}, func(ctx context.Context) error {
			return m.client.AcknowledgeNotification(ctx, item.id)
		})
	case actionNoticeYes, actionNoticeNo:
		return m.dispatchNoticeChoice(kind == actionNoticeYes, item)
	case actionNoticeEnableCrashReporting, actionNoticeDisableCrashReporting:
		enabled := kind == actionNoticeEnableCrashReporting
		return m.startWrite(operationMsg{name: "save crash reporting choice"}, func(ctx context.Context) error {
			return m.client.SetNotificationOption(ctx, item.id, "crashReportingEnabled", enabled)
		})
	}
	return m, nil
}

func (m Model) dispatchNoticeChoice(accepted bool, item notice) (Model, tea.Cmd) {
	if item.id != "fsWatcherNotification" {
		version := m.snapshot.System.URVersionMax
		return m.startWrite(operationMsg{name: "save usage reporting choice"}, func(ctx context.Context) error {
			return m.client.SetUsageReporting(ctx, version, accepted)
		})
	}
	if !accepted {
		return m.startWrite(operationMsg{name: "acknowledge watcher notice"}, func(ctx context.Context) error {
			return m.client.AcknowledgeNotification(ctx, item.id)
		})
	}
	folders := slices.Clone(m.snapshot.Config.Folders)
	return m.startBulk("enabling filesystem watchers", footerNote{"Filesystem watchers enabled", roleSuccess},
		func(ctx context.Context) syncthing.BulkFailures {
			return m.client.EnableWatchers(ctx, folders)
		})
}
