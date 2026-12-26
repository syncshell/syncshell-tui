// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/base64"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func onlineStatusModel(states ...string) Model {
	model := New(context.Background(), &fakeClient{}, Options{})
	model.link = linkOnline
	model.updatedAt = time.Now()
	model.snapshot.FolderStatus = map[string]syncthing.FolderStatus{}
	for index, state := range states {
		id := string(rune('a' + index))
		folder := syncthing.Folder{ID: id, Type: "sendreceive"}
		status := syncthing.FolderStatus{State: state}
		switch state {
		case "paused":
			folder.Paused, status.State = true, ""
		case "outofsync":
			status.State, status.NeedTotalItems = "idle", 1
		}
		model.snapshot.Config.Folders = append(model.snapshot.Config.Folders, folder)
		model.snapshot.FolderStatus[id] = status
	}
	return model
}

// decodeStatus parses one OSC 7501 report into its pairs, with msg decoded.
func decodeStatus(t *testing.T, sequence string) map[string]string {
	t.Helper()
	body, ok := strings.CutPrefix(sequence, "\x1b]7501;")
	if !ok || !strings.HasSuffix(body, "\x1b\\") {
		t.Fatalf("not an OSC 7501 report: %q", sequence)
	}
	pairs := map[string]string{}
	for _, pair := range strings.Split(strings.TrimSuffix(body, "\x1b\\"), ":") {
		key, value, _ := strings.Cut(pair, "=")
		if key == "msg" {
			decoded, err := base64.StdEncoding.DecodeString(value)
			if err != nil {
				t.Fatalf("msg is not base64 in %q", sequence)
			}
			value = string(decoded)
		}
		pairs[key] = value
	}
	return pairs
}

func TestProgramStatusMapping(t *testing.T) {
	t.Parallel()
	unreachable := New(context.Background(), &fakeClient{}, Options{})
	unreachable.linkErr = errors.New("connection refused")
	lost := onlineStatusModel()
	lost.link = linkDown
	offer := onlineStatusModel("idle")
	offer.snapshot.PendingDevices = map[string]syncthing.PendingDevice{"NEW": {Name: "evil\x1b]0;x\a"}}
	for _, test := range []struct {
		model      Model
		state, msg string
	}{
		{New(context.Background(), &fakeClient{}, Options{}), "working", "Connecting to Syncthing"},
		{unreachable, "error", "Cannot reach Syncthing"},
		{lost, "error", "Lost the connection to Syncthing"},
		{onlineStatusModel("stopped", "syncing"), "error", "1 folder with errors"},
		{offer, "blocked", "1 offer waiting for an answer"},
		{onlineStatusModel("syncing", "scanning", "syncing"), "working", "Syncing 2 folders"},
		{onlineStatusModel("scanning", "idle"), "working", "Scanning 1 folder"},
		{onlineStatusModel("paused", "paused"), "idle", "All folders paused"},
		{onlineStatusModel("outofsync", "idle"), "idle", "1 folder out of sync"},
		{onlineStatusModel("idle", "paused"), "idle", "Up to date"},
	} {
		pairs := decodeStatus(t, test.model.programStatus().sequence())
		if pairs["state"] != test.state || pairs["msg"] != test.msg || pairs["app"] != "syncshell-tui" ||
			(pairs["kind"] == "question") != (test.state == "blocked") {
			t.Errorf("%s / %s: got %v", test.state, test.msg, pairs)
		}
	}
}

func TestProgramStatusIsSentOnlyOnChange(t *testing.T) {
	t.Parallel()
	updated, command := onlineStatusModel("idle").Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	outputs, _ := rawOutputs(t, command)
	if len(outputs) != 1 || decodeStatus(t, outputs[0])["state"] != "idle" {
		t.Fatalf("first update sent %q", outputs)
	}
	updated, command = updated.(Model).Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	if outputs, _ = rawOutputs(t, command); len(outputs) != 0 {
		t.Fatalf("unchanged status was sent again: %q", outputs)
	}
	next := updated.(Model)
	next.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"a": {State: "scanning"}}
	_, command = next.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	if outputs, _ = rawOutputs(t, command); len(outputs) != 1 || decodeStatus(t, outputs[0])["state"] != "working" {
		t.Fatalf("changed status sent %q", outputs)
	}
}

// An error must not outlive the TUI in the tab; without a report, quitting
// sends nothing.
func TestProgramStatusIsClearedOnQuit(t *testing.T) {
	t.Parallel()
	model := onlineStatusModel()
	_, command := model.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if outputs, quit := rawOutputs(t, command); len(outputs) != 0 || !quit {
		t.Fatalf("quit without a report sent %q, quit = %v", outputs, quit)
	}
	model.statusSent = programStatus{"error", "Cannot reach Syncthing"}.sequence()
	updated, command := model.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if outputs, quit := rawOutputs(t, command); !quit || len(outputs) != 1 || outputs[0] != programStatusClear {
		t.Fatalf("quit sent %q, quit = %v", outputs, quit)
	}
	_, command = updated.(Model).Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if outputs, _ := rawOutputs(t, command); len(outputs) != 0 {
		t.Fatalf("second quit sent %q", outputs)
	}
}

func rawOutputs(t *testing.T, command tea.Cmd) ([]string, bool) {
	t.Helper()
	if command == nil {
		return nil, false
	}
	var outputs []string
	quit := false
	var visit func(tea.Msg)
	visit = func(message tea.Msg) {
		switch message := message.(type) {
		case tea.RawMsg:
			outputs = append(outputs, message.Msg.(string))
		case tea.QuitMsg:
			quit = true
		case tea.BatchMsg:
			for _, child := range message {
				if child != nil {
					visit(child())
				}
			}
		default:
			// tea.Sequence hides its commands in an unexported slice type.
			value := reflect.ValueOf(message)
			if value.Kind() == reflect.Slice {
				for index := range value.Len() {
					if child, ok := value.Index(index).Interface().(tea.Cmd); ok && child != nil {
						visit(child())
					}
				}
			}
		}
	}
	visit(command())
	return outputs, quit
}
