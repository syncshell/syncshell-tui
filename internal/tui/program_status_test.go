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
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func statusFolder(id, label string) syncthing.Folder {
	return syncthing.Folder{ID: id, Label: label, Type: "sendreceive",
		Devices: []syncthing.FolderDevice{{DeviceID: "SELF"}, {DeviceID: "PEER"}}}
}

func onlineStatusModel(
	folders []syncthing.Folder, statuses map[string]syncthing.FolderStatus,
) Model {
	model := New(context.Background(), &fakeClient{}, Options{})
	model.link = linkOnline
	model.updatedAt = time.Now()
	model.snapshot = syncthing.Snapshot{
		Config:       syncthing.Config{Folders: folders},
		FolderStatus: statuses,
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
		key, value, found := strings.Cut(pair, "=")
		if !found {
			t.Fatalf("pair without value in %q", sequence)
		}
		if key == "msg" {
			decoded, err := base64.StdEncoding.DecodeString(value)
			if err != nil {
				t.Fatalf("msg is not base64 in %q: %v", sequence, err)
			}
			value = string(decoded)
		}
		pairs[key] = value
	}
	return pairs
}

func TestProgramStatusMapping(t *testing.T) {
	t.Parallel()
	idleStatus := syncthing.FolderStatus{State: "idle"}
	tests := map[string]struct {
		model func() Model
		want  map[string]string
	}{
		"connecting": {
			model: func() Model { return New(context.Background(), &fakeClient{}, Options{}) },
			want:  map[string]string{"state": "working", "msg": "Connecting to Syncthing"},
		},
		"unreachable": {
			model: func() Model {
				model := New(context.Background(), &fakeClient{}, Options{})
				model.linkErr = errors.New("connection refused")
				return model
			},
			want: map[string]string{"state": "error", "msg": "Cannot reach Syncthing"},
		},
		"connection lost": {
			model: func() Model {
				model := onlineStatusModel(nil, nil)
				model.link = linkDown
				return model
			},
			want: map[string]string{"state": "error", "msg": "Lost the connection to Syncthing"},
		},
		"shut down by the user": {
			model: func() Model {
				model := onlineStatusModel(nil, nil)
				model.link = linkShutdown
				return model
			},
			want: map[string]string{"state": "idle", "msg": "Syncthing is shut down"},
		},
		"reconnect needed": {
			model: func() Model {
				model := onlineStatusModel(nil, nil)
				model.link = linkReconnect
				return model
			},
			want: map[string]string{"state": "blocked",
				"msg": "Connection settings changed; restart Syncshell TUI to reconnect"},
		},
		"restart wait": {
			model: func() Model {
				model := onlineStatusModel(nil, nil)
				model.link = linkDown
				model.restart = &restartWait{}
				return model
			},
			want: map[string]string{"state": "working", "msg": "Restarting Syncthing"},
		},
		"up to date": {
			model: func() Model {
				return onlineStatusModel([]syncthing.Folder{statusFolder("a", "Docs")},
					map[string]syncthing.FolderStatus{"a": idleStatus})
			},
			want: map[string]string{"state": "idle", "msg": "Up to date"},
		},
		"some paused": {
			model: func() Model {
				paused := statusFolder("b", "Music")
				paused.Paused = true
				return onlineStatusModel([]syncthing.Folder{statusFolder("a", "Docs"), paused},
					map[string]syncthing.FolderStatus{"a": idleStatus, "b": idleStatus})
			},
			want: map[string]string{"state": "idle", "msg": "Up to date, 1 folder paused"},
		},
		"all paused": {
			model: func() Model {
				paused := statusFolder("a", "Docs")
				paused.Paused = true
				return onlineStatusModel([]syncthing.Folder{paused},
					map[string]syncthing.FolderStatus{"a": idleStatus})
			},
			want: map[string]string{"state": "idle", "msg": "All folders paused"},
		},
		"out of sync while idle": {
			model: func() Model {
				return onlineStatusModel([]syncthing.Folder{statusFolder("a", "Docs")},
					map[string]syncthing.FolderStatus{"a": {State: "idle", NeedTotalItems: 3}})
			},
			want: map[string]string{"state": "idle", "msg": "1 folder out of sync"},
		},
		"syncing with a real percentage": {
			model: func() Model {
				return onlineStatusModel([]syncthing.Folder{statusFolder("a", "Docs")},
					map[string]syncthing.FolderStatus{"a": {State: "syncing", GlobalBytes: 400, NeedBytes: 100}})
			},
			want: map[string]string{"state": "working", "progress": "75", "msg": "Syncing Docs"},
		},
		"syncing without outstanding bytes": {
			model: func() Model {
				return onlineStatusModel([]syncthing.Folder{statusFolder("a", "Docs")},
					map[string]syncthing.FolderStatus{"a": {State: "sync-preparing", GlobalBytes: 400}})
			},
			want: map[string]string{"state": "working", "msg": "Syncing Docs"},
		},
		"syncing while another folder scans": {
			model: func() Model {
				return onlineStatusModel(
					[]syncthing.Folder{statusFolder("a", "Docs"), statusFolder("b", "Music")},
					map[string]syncthing.FolderStatus{
						"a": {State: "syncing", GlobalBytes: 400, NeedBytes: 100},
						"b": {State: "scanning"},
					})
			},
			want: map[string]string{"state": "working", "msg": "Syncing Docs"},
		},
		"scanning": {
			model: func() Model {
				return onlineStatusModel(
					[]syncthing.Folder{statusFolder("a", "Docs"), statusFolder("b", "Music")},
					map[string]syncthing.FolderStatus{"a": {State: "scanning"}, "b": {State: "scan-waiting"}})
			},
			want: map[string]string{"state": "working", "msg": "Scanning 2 folders"},
		},
		"device offer": {
			model: func() Model {
				model := onlineStatusModel(nil, nil)
				model.snapshot.PendingDevices = map[string]syncthing.PendingDevice{
					"ABCDEFG-HIJKLMN": {Name: "laptop"}}
				return model
			},
			want: map[string]string{"state": "blocked", "kind": "question",
				"msg": "Device laptop wants to connect"},
		},
		"folder offer": {
			model: func() Model {
				model := onlineStatusModel(nil, nil)
				model.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "PEER", Name: "phone"}}
				model.snapshot.PendingFolders = map[string]syncthing.PendingFolder{
					"photos": {OfferedBy: map[string]syncthing.FolderOffer{"PEER": {Label: "Photos"}}}}
				return model
			},
			want: map[string]string{"state": "blocked", "kind": "question",
				"msg": "phone offers folder Photos"},
		},
		"several offers": {
			model: func() Model {
				model := onlineStatusModel(nil, nil)
				model.snapshot.PendingDevices = map[string]syncthing.PendingDevice{
					"ABCDEFG": {Name: "laptop"}, "HIJKLMN": {}}
				return model
			},
			want: map[string]string{"state": "blocked", "kind": "question",
				"msg": "2 offers wait for an answer"},
		},
		"folder error outranks offers and syncing": {
			model: func() Model {
				model := onlineStatusModel(
					[]syncthing.Folder{statusFolder("a", "Docs"), statusFolder("b", "Music")},
					map[string]syncthing.FolderStatus{
						"a": {State: "idle", PullErrors: 2},
						"b": {State: "syncing", GlobalBytes: 10, NeedBytes: 5},
					})
				model.snapshot.PendingDevices = map[string]syncthing.PendingDevice{"ABCDEFG": {}}
				return model
			},
			want: map[string]string{"state": "error", "msg": "Folder Docs has errors"},
		},
		"several folder errors": {
			model: func() Model {
				return onlineStatusModel(
					[]syncthing.Folder{statusFolder("a", "Docs"), statusFolder("b", "Music")},
					map[string]syncthing.FolderStatus{
						"a": {State: "error", Error: "folder path missing"},
						"b": {State: "idle", Errors: 1},
					})
			},
			want: map[string]string{"state": "error", "msg": "2 folders have errors"},
		},
		"offer outranks syncing": {
			model: func() Model {
				model := onlineStatusModel([]syncthing.Folder{statusFolder("a", "Docs")},
					map[string]syncthing.FolderStatus{"a": {State: "syncing", GlobalBytes: 10, NeedBytes: 5}})
				model.snapshot.PendingDevices = map[string]syncthing.PendingDevice{"ABCDEFG": {Name: "laptop"}}
				return model
			},
			want: map[string]string{"state": "blocked", "kind": "question",
				"msg": "Device laptop wants to connect"},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := decodeStatus(t, test.model().programStatus().sequence())
			test.want["app"] = "syncshell-tui"
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("got %v, want %v", got, test.want)
			}
		})
	}
}

func TestProgramStatusEncoding(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status programStatus
		want   string
	}{
		{programStatus{state: "working", progress: 42, msg: "Syncing Docs"},
			"\x1b]7501;state=working:app=syncshell-tui:progress=42:msg=U3luY2luZyBEb2Nz\x1b\\"},
		{programStatus{state: "working", progress: -1, msg: "Scanning"},
			"\x1b]7501;state=working:app=syncshell-tui:msg=U2Nhbm5pbmc=\x1b\\"},
		// kind and progress mean nothing outside the states that carry them.
		{programStatus{state: "idle", kind: "question", progress: 10, msg: "Up to date"},
			"\x1b]7501;state=idle:app=syncshell-tui:msg=VXAgdG8gZGF0ZQ==\x1b\\"},
		{programStatus{state: "blocked", kind: "question", progress: -1},
			"\x1b]7501;state=blocked:app=syncshell-tui:kind=question\x1b\\"},
	}
	for _, test := range tests {
		if got := test.status.sequence(); got != test.want {
			t.Errorf("%+v encoded %q, want %q", test.status, got, test.want)
		}
	}
	// Every value stays inside the protocol's value alphabet.
	const valueAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_.,+/=-"
	sequence := programStatus{state: "working", progress: 5, msg: "ä/ö+ü?=\u00ff"}.sequence()
	body := strings.TrimSuffix(strings.TrimPrefix(sequence, "\x1b]7501;"), "\x1b\\")
	for _, pair := range strings.Split(body, ":") {
		_, value, _ := strings.Cut(pair, "=")
		for _, character := range value {
			if !strings.ContainsRune(valueAlphabet, character) {
				t.Fatalf("value %q holds %q outside the protocol alphabet", value, character)
			}
		}
	}
}

func TestProgramStatusSanitizesNames(t *testing.T) {
	t.Parallel()
	hostile := "Evil\n\x1b]7501;state=clear\x07\t\u202eexe.txt\u200b" + strings.Repeat("x", 300)
	model := onlineStatusModel([]syncthing.Folder{statusFolder("a", hostile)},
		map[string]syncthing.FolderStatus{"a": {State: "scanning"}})
	model.snapshot.PendingDevices = map[string]syncthing.PendingDevice{
		"ABCDEFG": {Name: "\u009b31mred\u2066"}}
	for _, status := range []programStatus{model.programStatus(), func() programStatus {
		model.snapshot.PendingDevices = nil
		return model.programStatus()
	}()} {
		sequence := status.sequence()
		if strings.Count(sequence, "\x1b") != 2 || strings.ContainsRune(sequence, '\a') {
			t.Fatalf("a name escaped into the sequence: %q", sequence)
		}
		msg := decodeStatus(t, sequence)["msg"]
		if !utf8.ValidString(msg) || len(msg) > 2048 {
			t.Fatalf("msg is not short valid UTF-8: %q", msg)
		}
		for _, character := range msg {
			if unicode.IsControl(character) || unicode.Is(unicode.Cf, character) {
				t.Fatalf("msg %q keeps %U", msg, character)
			}
		}
		if utf8.RuneCountInString(msg) > programStatusNameLimit+40 {
			t.Fatalf("msg %q was not shortened", msg)
		}
	}
}

// rawOutputs runs a command tree and returns, in order, the raw terminal
// output it requests and whether it ends with a quit.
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

func TestProgramStatusIsSentOnlyOnChange(t *testing.T) {
	t.Parallel()
	model := onlineStatusModel([]syncthing.Folder{statusFolder("a", "Docs")},
		map[string]syncthing.FolderStatus{"a": {State: "idle"}})
	updated, command := model.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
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
	outputs, _ = rawOutputs(t, command)
	if len(outputs) != 1 || decodeStatus(t, outputs[0])["state"] != "working" {
		t.Fatalf("changed status sent %q", outputs)
	}
}

func TestProgramStatusIsClearedOnQuit(t *testing.T) {
	t.Parallel()
	model := onlineStatusModel(nil, nil)
	model.statusSent = programStatus{
		state: "error", progress: -1, msg: "Cannot reach Syncthing"}.sequence()
	updated, command := model.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	outputs, quit := rawOutputs(t, command)
	if !quit || len(outputs) != 1 || outputs[0] != programStatusClear {
		t.Fatalf("quit sent %q, quit = %v", outputs, quit)
	}
	// Nothing follows the clear, and a second quit does not clear twice.
	_, command = updated.(Model).Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if outputs, quit = rawOutputs(t, command); len(outputs) != 0 || !quit {
		t.Fatalf("second quit sent %q, quit = %v", outputs, quit)
	}
}

func TestProgramStatusQuitWithoutReportSendsNothing(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	_, command := model.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if outputs, quit := rawOutputs(t, command); len(outputs) != 0 || !quit {
		t.Fatalf("quit without a report sent %q, quit = %v", outputs, quit)
	}
}
