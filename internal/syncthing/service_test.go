// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestShareFolderPreservesExistingMembersAndUnknownFields(t *testing.T) {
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
		case http.MethodPut:
			var folder map[string]any
			_ = json.NewDecoder(request.Body).Decode(&folder)
			written <- folder
			response.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)
	if err := client.ShareFolder(context.Background(), "folder", "REMOTE"); err != nil {
		t.Fatal(err)
	}
	folder := <-written
	if folder["unknown"] != "keep" {
		t.Fatal("sharing discarded an unknown folder field")
	}
	devices, _ := folder["devices"].([]any)
	if len(devices) != 2 || devices[0].(map[string]any)["introducedBy"] != "INTRODUCER" ||
		devices[1].(map[string]any)["deviceID"] != "REMOTE" {
		t.Fatalf("shared devices = %#v", devices)
	}
}

func TestCompleteConfigRoundTripUsesConfigEndpoint(t *testing.T) {
	t.Parallel()
	written := make(chan json.RawMessage, 1)
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/rest/config" {
			t.Errorf("config path = %q", request.URL.Path)
		}
		switch request.Method {
		case http.MethodGet:
			io.WriteString(response, `{"future":{"enabled":true}}`)
		case http.MethodPut:
			body, _ := io.ReadAll(request.Body)
			written <- body
			response.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)
	document, err := client.ConfigDocument(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := client.ReplaceConfigDocument(context.Background(), document); err != nil {
		t.Fatal(err)
	}
	if !sameDocument(document, <-written) {
		t.Fatalf("written config differs: %s", document)
	}
}

func sameDocument(left, right json.RawMessage) bool {
	var leftValue, rightValue any
	return json.Unmarshal(left, &leftValue) == nil &&
		json.Unmarshal(right, &rightValue) == nil &&
		reflect.DeepEqual(leftValue, rightValue)
}

func TestIgnorePendingFolderPreservesOtherIgnoredOffers(t *testing.T) {
	t.Parallel()
	written := make(chan map[string]any, 1)
	dismissed := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch {
		case request.Method == http.MethodGet:
			if request.URL.Path != "/rest/config/devices/REMOTE" {
				t.Errorf("device path = %q", request.URL.Path)
			}
			io.WriteString(response,
				`{"deviceID":"REMOTE","unknown":"keep","ignoredFolders":[{"id":"other","label":"Other"}]}`)
		case request.Method == http.MethodPut:
			var device map[string]any
			_ = json.NewDecoder(request.Body).Decode(&device)
			written <- device
			response.WriteHeader(http.StatusNoContent)
		case request.Method == http.MethodDelete:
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
	if device["unknown"] != "keep" {
		t.Fatal("ignoring an offer discarded an unknown device field")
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
		switch {
		case request.Method == http.MethodGet:
			if request.URL.Path != "/rest/config" {
				t.Errorf("config path = %q", request.URL.Path)
			}
			io.WriteString(response,
				`{"remoteIgnoredDevices":[{"deviceID":"OTHER","name":"Other"}]}`)
		case request.Method == http.MethodPatch:
			var config map[string]any
			_ = json.NewDecoder(request.Body).Decode(&config)
			written <- config
			response.WriteHeader(http.StatusNoContent)
		case request.Method == http.MethodDelete:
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
	ignored, _ := (<-written)["remoteIgnoredDevices"].([]any)
	if len(ignored) != 2 || ignored[0].(map[string]any)["deviceID"] != "OTHER" ||
		ignored[1].(map[string]any)["deviceID"] != "REMOTE" {
		t.Fatalf("ignored devices = %#v", ignored)
	}
	if query := <-dismissed; query != "device=REMOTE" {
		t.Fatalf("dismiss query = %q", query)
	}
}
