// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
)

func (m Model) dispatchNoticeAction(action string) (Model, tea.Cmd, bool) {
	if !strings.HasPrefix(action, "notice-") {
		return m, nil, false
	}
	item, selected := m.selectedNotice()
	switch action {
	case "notice-settings":
		section := syncthing.SectionGUI
		if selected && item.id == "channelNotification" {
			section = syncthing.SectionOptions
		}
		updated, command := m.openSectionEditor(section)
		return updated, command, true
	case "notice-restart":
		updated, command, _ := m.dispatchConfirmationAction("restart")
		return updated, command, true
	case "notice-add-device":
		if selected {
			updated, command := m.openPrefilledResourceEditor(syncthing.ResourceDevice, map[string]any{
				"deviceID": item.deviceID, "name": item.device.Name,
				"addresses": []string{"dynamic"},
			})
			return updated, command, true
		}
	case "notice-add":
		if selected {
			prefill := map[string]any{"id": item.folderID, "label": item.offer.Label}
			if item.offer.ReceiveEncrypted {
				prefill["type"] = "receiveencrypted"
			}
			updated, command := m.openPrefilledResourceEditor(syncthing.ResourceFolder, prefill)
			updated.editor.shareDeviceID = item.deviceID
			return updated, command, true
		}
	case "notice-share":
		if selected && item.offer.RemoteEncrypted {
			updated, command := m.openShareEditor(item.folderID, item.deviceID)
			return updated, command, true
		}
		if selected {
			updated, command := m.startOperation("share folder", func(ctx context.Context) error {
				return m.client.ShareFolder(ctx, item.folderID, item.deviceID)
			})
			return updated, command, true
		}
	case "notice-ignore":
		if selected {
			updated, command := m.startOperation("ignore offer", func(ctx context.Context) error {
				return m.client.IgnorePending(ctx, item.deviceID, item.folderID,
					item.device.Name, item.device.Address, item.offer.Label)
			})
			return updated, command, true
		}
	case "notice-dismiss":
		if selected {
			updated, command := m.startOperation("dismiss offer", func(ctx context.Context) error {
				return m.client.DismissPending(ctx, item.deviceID, item.folderID)
			})
			return updated, command, true
		}
	case "notice-acknowledge", "notice-ok":
		if selected && item.id == "errors" {
			updated, command := m.startOperation("clear errors", m.client.ClearErrors)
			return updated, command, true
		}
		if selected {
			updated, command := m.startOperation("acknowledge notice", func(ctx context.Context) error {
				return m.client.AcknowledgeNotification(ctx, item.id)
			})
			return updated, command, true
		}
	case "notice-preview":
		updated, command := m.openViewer("usage-report")
		return updated, command, true
	case "notice-yes", "notice-no":
		return m.dispatchNoticeChoice(action, item, selected)
	case "notice-disable-crash-reporting", "notice-enable-crash-reporting":
		if selected {
			enabled := action == "notice-enable-crash-reporting"
			updated, command := m.startOperation("save crash reporting choice", func(ctx context.Context) error {
				return m.client.SetNotificationOption(ctx, item.id, "crashReportingEnabled", enabled)
			})
			return updated, command, true
		}
	}
	return m, nil, true
}

func (m Model) dispatchNoticeChoice(
	action string,
	item notice,
	selected bool,
) (Model, tea.Cmd, bool) {
	if !selected {
		return m, nil, true
	}
	if item.id == "fsWatcherNotification" {
		if action == "notice-no" {
			updated, command := m.startOperation("acknowledge watcher notice", func(ctx context.Context) error {
				return m.client.AcknowledgeNotification(ctx, item.id)
			})
			return updated, command, true
		}
		folders := append([]syncthing.Folder(nil), m.snapshot.Config.Folders...)
		updated, command := m.startBulk(
			"enable filesystem watchers",
			func(ctx context.Context) syncthing.BulkFailures {
				return m.client.EnableWatchers(ctx, folders)
			},
		)
		return updated, command, true
	}
	accepted := action == "notice-yes"
	version := m.snapshot.System.URVersionMax
	updated, command := m.startOperation("save usage reporting choice", func(ctx context.Context) error {
		return m.client.SetUsageReporting(ctx, version, accepted)
	})
	return updated, command, true
}
