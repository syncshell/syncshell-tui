// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

type contentRequest struct {
	method string
	path   string
	query  url.Values
	body   json.RawMessage
}

func TestFolderItemAndPriorityRequests(t *testing.T) {
	t.Parallel()
	requests := make(chan contentRequest, 5)
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		requests <- contentRequest{request.Method, request.URL.Path, request.URL.Query(), body}
		response.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/rest/db/need", "/rest/db/prio":
			io.WriteString(response, `{"queued":[{"name":"queued.txt"}]}`)
		case "/rest/folder/errors":
			io.WriteString(response, `{"errors":[{"path":"failed.txt","error":"failed"}]}`)
		default:
			io.WriteString(response, `{"files":[{"name":"file.txt"}]}`)
		}
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)

	tests := []struct {
		kind   ItemKind
		path   string
		device string
	}{
		{ItemsNeeded, "/rest/db/need", ""},
		{ItemsFailed, "/rest/folder/errors", ""},
		{ItemsLocalChanges, "/rest/db/localchanged", ""},
		{ItemsRemoteNeeded, "/rest/db/remoteneed", "REMOTE"},
	}
	for _, test := range tests {
		page, err := client.FolderItems(context.Background(), test.kind,
			"folder", test.device, 2, 15)
		if err != nil || len(page.Items(test.kind)) != 1 {
			t.Fatalf("%s items = %#v, %v", test.kind, page, err)
		}
		request := <-requests
		if request.method != http.MethodGet || request.path != test.path ||
			request.query.Get("folder") != "folder" ||
			request.query.Get("page") != "2" || request.query.Get("perpage") != "15" {
			t.Fatalf("%s request = %#v", test.kind, request)
		}
		if test.device != "" && request.query.Get("device") != test.device {
			t.Fatalf("remote device query = %q", request.query.Get("device"))
		}
	}
	page, err := client.Prioritize(context.Background(), "folder", "queued.txt", 2, 15)
	if err != nil || len(page.Queued) != 1 {
		t.Fatalf("priority response = %#v, %v", page, err)
	}
	request := <-requests
	if request.method != http.MethodPost || request.path != "/rest/db/prio" ||
		request.query.Get("file") != "queued.txt" {
		t.Fatalf("priority request = %#v", request)
	}
}

func TestVersionsAndRecoveryRequests(t *testing.T) {
	t.Parallel()
	requests := make(chan contentRequest, 5)
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		requests <- contentRequest{request.Method, request.URL.Path, request.URL.Query(), body}
		response.Header().Set("Content-Type", "application/json")
		switch {
		case request.Method == http.MethodGet && request.URL.Path == "/rest/folder/versions":
			io.WriteString(response, `{"file.txt":[{"versionTime":"2026-09-09T12:00:00Z","size":4}]}`)
		case request.Method == http.MethodPost && request.URL.Path == "/rest/folder/versions":
			io.WriteString(response, `{"failed.txt":"permission denied"}`)
		default:
			response.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)

	versions, err := client.Versions(context.Background(), "folder")
	if err != nil || len(versions["file.txt"]) != 1 {
		t.Fatalf("versions = %#v, %v", versions, err)
	}
	request := <-requests
	if request.method != http.MethodGet || request.query.Get("folder") != "folder" {
		t.Fatalf("versions request = %#v", request)
	}
	selected := time.Date(2026, 9, 9, 12, 0, 0, 0, time.UTC)
	failures, err := client.RestoreVersions(context.Background(), "folder",
		RestoreSelection{"file.txt": selected})
	if err != nil || failures["failed.txt"] == "" {
		t.Fatalf("restore failures = %#v, %v", failures, err)
	}
	request = <-requests
	var body RestoreSelection
	if err := json.Unmarshal(request.body, &body); err != nil || !body["file.txt"].Equal(selected) {
		t.Fatalf("restore body = %s, %v", request.body, err)
	}
	if err := client.Override(context.Background(), "folder"); err != nil {
		t.Fatal(err)
	}
	if err := client.Revert(context.Background(), "folder"); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"/rest/db/override", "/rest/db/revert"} {
		request = <-requests
		if request.method != http.MethodPost || request.path != expected ||
			request.query.Get("folder") != "folder" {
			t.Fatalf("recovery request = %#v", request)
		}
	}
}

func newTestClient(t *testing.T, endpoint string) *Client {
	t.Helper()
	client, err := NewClient(Target{Endpoint: endpoint, apiKey: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return client
}

func TestThemesUseSelectedAssetRoot(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/proxy/themes.json" || request.Header.Get("X-API-Key") != "secret" {
			http.NotFound(response, request)
			return
		}
		io.WriteString(response, `{"themes":["default","dark"]}`)
	}))
	defer server.Close()
	client := newTestClient(t, server.URL+"/proxy")
	themes, err := client.Themes(context.Background())
	if err != nil || len(themes) != 2 || themes[1] != "dark" {
		t.Fatalf("themes = %#v, %v", themes, err)
	}
}

func TestRestoreTagWaitRespectsCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := waitPastRestoreTags(ctx, RestoreSelection{
		"file.txt": time.Now().Add(time.Minute),
	})
	var requestError *Error
	if !errors.As(err, &requestError) || requestError.Kind != ErrorCanceled {
		t.Fatalf("error = %#v", err)
	}
}
