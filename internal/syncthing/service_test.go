// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestShareFolderPatchesOnlyMembers(t *testing.T) {
	t.Parallel()
	written := make(chan map[string]any, 1)
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/rest/config/folders/folder" {
			t.Errorf("share path = %q", request.URL.Path)
		}
		switch request.Method {
		case http.MethodGet:
			io.WriteString(response,
				`{"id":"folder","unknown":"keep","devices":[{"deviceID":"LOCAL","introducedBy":"INTRODUCER"}]}`)
		case http.MethodPatch:
			var folder map[string]any
			_ = json.NewDecoder(request.Body).Decode(&folder)
			written <- folder
			response.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s", request.Method)
		}
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)
	if err := client.ShareFolder(context.Background(), "folder", "REMOTE"); err != nil {
		t.Fatal(err)
	}
	folder := <-written
	if len(folder) != 1 {
		t.Fatalf("share patched more than the member list: %#v", folder)
	}
	devices, _ := folder["devices"].([]any)
	if len(devices) != 2 || devices[0].(map[string]any)["introducedBy"] != "INTRODUCER" ||
		devices[1].(map[string]any)["deviceID"] != "REMOTE" {
		t.Fatalf("shared devices = %#v", devices)
	}
}

func TestIgnorePendingFolderPatchesOnlyIgnoredFolders(t *testing.T) {
	t.Parallel()
	written := make(chan map[string]any, 1)
	dismissed := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.Method {
		case http.MethodGet:
			if request.URL.Path != "/rest/config/devices/REMOTE" {
				t.Errorf("device path = %q", request.URL.Path)
			}
			io.WriteString(response,
				`{"deviceID":"REMOTE","unknown":"keep","ignoredFolders":[{"id":"other","label":"Other"}]}`)
		case http.MethodPatch:
			var device map[string]any
			_ = json.NewDecoder(request.Body).Decode(&device)
			written <- device
			response.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			if request.URL.Path != "/rest/cluster/pending/folders" {
				t.Errorf("dismiss path = %q", request.URL.Path)
			}
			dismissed <- request.URL.RawQuery
			response.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)
	if err := client.IgnorePending(context.Background(), "REMOTE", "offered",
		"", "", "Offered"); err != nil {
		t.Fatal(err)
	}
	device := <-written
	if len(device) != 1 {
		t.Fatalf("ignore patched more than the ignored folders: %#v", device)
	}
	ignored, _ := device["ignoredFolders"].([]any)
	if len(ignored) != 2 || ignored[0].(map[string]any)["id"] != "other" ||
		ignored[1].(map[string]any)["id"] != "offered" {
		t.Fatalf("ignored folders = %#v", ignored)
	}
	if query := <-dismissed; query != "device=REMOTE&folder=offered" {
		t.Fatalf("dismiss query = %q", query)
	}
}

func TestIgnorePendingDevicePreservesOtherIgnoredDevices(t *testing.T) {
	t.Parallel()
	written := make(chan map[string]any, 1)
	dismissed := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.Method {
		case http.MethodGet:
			if request.URL.Path != "/rest/config" {
				t.Errorf("config path = %q", request.URL.Path)
			}
			io.WriteString(response,
				`{"version":37,"remoteIgnoredDevices":[{"deviceID":"OTHER","name":"Other"}]}`)
		case http.MethodPatch:
			// As Syncthing: the whole configuration has no PATCH.
			response.WriteHeader(http.StatusMethodNotAllowed)
		case http.MethodPut:
			var config map[string]any
			_ = json.NewDecoder(request.Body).Decode(&config)
			written <- config
			response.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			if request.URL.Path != "/rest/cluster/pending/devices" {
				t.Errorf("dismiss path = %q", request.URL.Path)
			}
			dismissed <- request.URL.RawQuery
			response.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)
	if err := client.IgnorePending(context.Background(), "REMOTE", "",
		"Remote", "tcp://remote", ""); err != nil {
		t.Fatal(err)
	}
	config := <-written
	if config["version"] != float64(37) {
		t.Fatalf("the rest of the configuration was not kept: %#v", config)
	}
	ignored, _ := config["remoteIgnoredDevices"].([]any)
	if len(ignored) != 2 || ignored[0].(map[string]any)["deviceID"] != "OTHER" ||
		ignored[1].(map[string]any)["deviceID"] != "REMOTE" {
		t.Fatalf("ignored devices = %#v", ignored)
	}
	if query := <-dismissed; query != "device=REMOTE" {
		t.Fatalf("dismiss query = %q", query)
	}
}

// Syncthing answers an invalid device ID with an error field and HTTP 200; that
// came out as an empty canonical ID and a misleading message.
func TestInvalidDeviceIDIsToldAsInvalid(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		io.WriteString(response, `{"error":"incorrect length"}`)
	}))
	defer server.Close()
	_, err := newTestClient(t, server.URL).ValidateDeviceID(context.Background(), "ABC")
	if err == nil || !strings.Contains(err.Error(), "not valid: incorrect length") {
		t.Fatalf("error = %v", err)
	}
}

// A-17: a broken ignore pattern was reported as saved; Syncthing answers 200
// with the error in the body and stops the folder.
func TestBrokenIgnorePatternIsReported(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		io.WriteString(response, `{"ignore":["[broken"],"expanded":[],"error":"invalid pattern \"[broken\" in ignore file: parse error"}`)
	}))
	defer server.Close()
	err := newTestClient(t, server.URL).ReplaceIgnorePatterns(context.Background(), "docs", []string{"[broken"})
	if err == nil || !strings.Contains(err.Error(), "invalid pattern") {
		t.Fatalf("error = %v", err)
	}
}
