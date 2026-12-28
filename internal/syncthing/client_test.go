// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package syncthing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHydrateReadsSnapshotAndPreservesTargetIdentity(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	paths := make(map[string]int)
	var cursorFilter string
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-API-Key") != "secret" {
			t.Errorf("API key header = %q", request.Header.Get("X-API-Key"))
		}
		mu.Lock()
		paths[request.URL.Path]++
		mu.Unlock()
		response.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/proxy/rest/config":
			io.WriteString(response, `{"folders":[{"id":"alpha","label":"Alpha"}],"devices":[{"deviceID":"LOCAL"}]}`)
		case "/proxy/rest/system/status":
			io.WriteString(response, `{"myID":"LOCAL"}`)
		case "/proxy/rest/system/version":
			io.WriteString(response, `{"version":"v2.1.3"}`)
		case "/proxy/rest/system/connections":
			io.WriteString(response, `{"connections":{}}`)
		case "/proxy/rest/stats/folder", "/proxy/rest/stats/device",
			"/proxy/rest/cluster/pending/devices", "/proxy/rest/cluster/pending/folders":
			io.WriteString(response, `{}`)
		case "/proxy/rest/system/error":
			io.WriteString(response, `{"errors":[]}`)
		case "/proxy/rest/system/discovery":
			io.WriteString(response,
				`{"REMOTE":{"addresses":["tcp://host:22000/?token=secret"]}}`)
		case "/proxy/rest/db/status":
			if request.URL.Query().Get("folder") != "alpha" {
				t.Errorf("folder query = %q", request.URL.RawQuery)
			}
			io.WriteString(response, `{"state":"idle","globalFiles":3}`)
		case "/proxy/rest/events":
			mu.Lock()
			cursorFilter = request.URL.Query().Get("events")
			mu.Unlock()
			io.WriteString(response, `[{"id":42,"type":"StateChanged"}]`)
		default:
			http.NotFound(response, request)
		}
	}))
	t.Cleanup(server.Close)

	client, err := NewClient(Target{
		Endpoint:         server.URL + "/proxy",
		ExpectedDeviceID: "LOCAL",
		apiKey:           "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	snapshot, err := client.Hydrate(context.Background(), []string{"StateChanged", "FolderSummary"})
	if err != nil {
		t.Fatal(err)
	}
	// Syncthing numbers each event filter on its own; a cursor from another
	// filter makes the poll wait for events that never come.
	mu.Lock()
	filter := cursorFilter
	mu.Unlock()
	if filter != "StateChanged,FolderSummary" {
		t.Fatalf("cursor came from filter %q, not the polled one", filter)
	}
	if snapshot.Cursor != 42 || snapshot.FolderStatus["alpha"].GlobalFiles != 3 {
		t.Fatalf("snapshot = %#v", snapshot)
	}
	if len(snapshot.Warnings) == 0 {
		t.Fatal("optional endpoint failures were not retained as warnings")
	}
	if addresses := snapshot.Discovery["REMOTE"].Addresses; len(addresses) != 1 || addresses[0] != "tcp://host:22000" {
		t.Fatalf("discovery addresses = %#v", addresses)
	}
	if paths["/proxy/rest/config"] != 1 || paths["/proxy/rest/db/status"] != 1 {
		t.Fatalf("request counts = %#v", paths)
	}
}

// The names of folders and devices show as soon as the base is read, so it must
// stay small, however many of them there are.
func TestHydrateBaseTakesThreeRequests(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		mu.Lock()
		asked = append(asked, request.URL.Path)
		mu.Unlock()
		switch request.URL.Path {
		case "/rest/events":
			io.WriteString(response, `[]`)
		case "/rest/config":
			io.WriteString(response, `{"folders":[{"id":"a","devices":[{"deviceID":"B"}]},{"id":"b"}],"devices":[{"deviceID":"B"}]}`)
		case "/rest/system/status":
			io.WriteString(response, `{"myID":"LOCAL"}`)
		default:
			http.NotFound(response, request)
		}
	}))
	t.Cleanup(server.Close)
	client := newTestClient(t, server.URL)
	snapshot, err := client.HydrateBase(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	// The cursor comes first: every later part is then newer than it.
	want := []string{"/rest/events", "/rest/config", "/rest/system/status"}
	if mu.Lock(); !slices.Equal(asked, want) {
		t.Errorf("asked %q, want %q", asked, want)
	}
	mu.Unlock()
	if len(snapshot.Config.Folders) != 2 {
		t.Errorf("folders = %+v", snapshot.Config.Folders)
	}
	if snapshot.FolderStatus != nil || snapshot.Completion != nil || snapshot.Connections.Connections != nil {
		t.Error("a part not read yet must stay nil, so that it shows as loading")
	}
}

func TestHydrateRejectsUnexpectedIdentity(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/rest/events" {
			io.WriteString(response, `[]`)
			return
		}
		io.WriteString(response, `{"myID":"ACTUAL"}`)
	}))
	defer server.Close()
	client, err := NewClient(Target{
		Endpoint:         server.URL,
		ExpectedDeviceID: "EXPECTED",
		apiKey:           "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_, err = client.Hydrate(context.Background(), nil)
	assertSafeError(t, err, "identity does not match")
}

func TestGranularMutations(t *testing.T) {
	t.Parallel()
	type observed struct {
		method string
		path   string
		query  string
		body   map[string]any
	}
	requests := make(chan observed, 3)
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		var body map[string]any
		if request.Body != nil {
			_ = json.NewDecoder(request.Body).Decode(&body)
		}
		requests <- observed{request.Method, request.URL.EscapedPath(), request.URL.RawQuery, body}
		response.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)

	if err := client.SetFolderPaused(context.Background(), "folder one", true); err != nil {
		t.Fatal(err)
	}
	if err := client.SetDevicePaused(context.Background(), "DEVICE/ID", false); err != nil {
		t.Fatal(err)
	}
	if err := client.Scan(context.Background(), "folder one", "sub dir"); err != nil {
		t.Fatal(err)
	}

	folder := <-requests
	device := <-requests
	scan := <-requests
	if folder.method != http.MethodPatch || folder.path != "/rest/config/folders/folder%20one" ||
		folder.body["paused"] != true {
		t.Fatalf("folder request = %#v", folder)
	}
	if device.method != http.MethodPatch ||
		device.path != "/rest/config/devices/DEVICE%2FID" || device.body["paused"] != false {
		t.Fatalf("device request = %#v", device)
	}
	if scan.method != http.MethodPost || scan.path != "/rest/db/scan" ||
		scan.query != "folder=folder+one&sub=sub+dir" {
		t.Fatalf("scan request = %#v", scan)
	}
}

func TestRequestCancellation(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		<-request.Context().Done()
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := client.Events(ctx, 0, 1, 30, nil)
	assertSafeError(t, err, "request timed out")
}

func TestRunBoundedLimitsConcurrency(t *testing.T) {
	t.Parallel()
	const limit = 4
	started := make(chan struct{}, 20)
	release := make(chan struct{})
	var active atomic.Int64
	var maximum atomic.Int64
	requests := make([]func(), 20)
	for index := range requests {
		requests[index] = func() {
			current := active.Add(1)
			for {
				previous := maximum.Load()
				if current <= previous || maximum.CompareAndSwap(previous, current) {
					break
				}
			}
			started <- struct{}{}
			<-release
			active.Add(-1)
		}
	}
	done := make(chan struct{})
	go func() {
		runBounded(len(requests), limit, func(index int) { requests[index]() })
		close(done)
	}()
	for range limit {
		<-started
	}
	select {
	case <-started:
		t.Fatal("more than four requests started concurrently")
	default:
	}
	close(release)
	<-done
	if maximum.Load() != limit {
		t.Fatalf("maximum concurrency = %d", maximum.Load())
	}
}

func TestAcknowledgeNotificationPreservesOtherNotices(t *testing.T) {
	t.Parallel()
	patched := make(chan map[string]any, 1)
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch {
		case request.Method == http.MethodGet && request.URL.Path == "/rest/config/options":
			io.WriteString(response,
				`{"unackedNotificationIDs":["first","selected","last"]}`)
		case request.Method == http.MethodPatch && request.URL.Path == "/rest/config/options":
			var body map[string]any
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			patched <- body
			response.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(response, request)
		}
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)
	if err := client.AcknowledgeNotification(context.Background(), "selected"); err != nil {
		t.Fatal(err)
	}
	values, ok := (<-patched)["unackedNotificationIDs"].([]any)
	if !ok || len(values) != 2 || values[0] != "first" || values[1] != "last" {
		t.Fatalf("remaining notices = %#v", values)
	}
}

func TestRedirectCannotEscapeReverseProxyPrefix(t *testing.T) {
	t.Parallel()
	outsideCredential := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/proxy/rest/system/version" {
			http.Redirect(response, request, "/outside", http.StatusFound)
			return
		}
		if request.URL.Path == "/outside" {
			outsideCredential <- request.Header.Get("X-API-Key")
		}
	}))
	defer server.Close()
	client := newTestClient(t, server.URL+"/proxy")
	var version Version
	if err := client.get(context.Background(), "system/version", nil, &version); err == nil {
		t.Fatal("redirect outside prefix was followed")
	}
	select {
	case credential := <-outsideCredential:
		t.Fatalf("outside path received credential %q", credential)
	default:
	}
}

func TestHTTPErrorRedactsCredentialAndControls(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		response.WriteHeader(http.StatusBadRequest)
		io.WriteString(response, "invalid secret\nvalue")
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)
	var result any
	err := client.get(context.Background(), "test", nil, &result)
	if err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "\n") ||
		!strings.Contains(err.Error(), "invalid [redacted] value") {
		t.Fatalf("error = %q", err)
	}
}

func TestSystemActionsUseExplicitPOSTEndpoints(t *testing.T) {
	t.Parallel()
	paths := make(chan string, 3)
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.Header.Get("X-API-Key") != "secret" {
			http.Error(response, "invalid request", http.StatusBadRequest)
			return
		}
		paths <- request.URL.Path
		response.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)
	for _, action := range []func(context.Context) error{
		client.Restart, client.Shutdown,
	} {
		if err := action(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	for _, expected := range []string{
		"/rest/system/restart", "/rest/system/shutdown",
	} {
		if actual := <-paths; actual != expected {
			t.Fatalf("action path = %q, want %q", actual, expected)
		}
	}
}

func TestTransportFailureClassification(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	// A request URL naming TLS must not turn a refused connection into a TLS failure.
	refused, err := NewClient(Target{Endpoint: "http://" + address + "/tls-certificate"})
	if err != nil {
		t.Fatal(err)
	}
	defer refused.Close()
	err = refused.get(context.Background(), "db/status", url.Values{"folder": {"tls"}}, nil)
	assertSafeError(t, err, "could not connect")

	server := httptest.NewTLSServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		response.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	unverified, err := NewClient(Target{Endpoint: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer unverified.Close()
	err = unverified.get(context.Background(), "system/status", nil, nil)
	assertSafeError(t, err, "TLS verification failed")
	if !isTLSFailure(fmt.Errorf("%w: peer certificate mismatch", errPinnedCertificate)) {
		t.Fatal("pin rejection was not classified as a TLS failure")
	}
}

// Syncthing's API listener waits up to 1 s for the first byte of each new
// connection, so no connection may stay silent. And it answers a scan only
// at its end: meanwhile a pause and the reads must go through.
func TestNoSilentConnectionAndNoWaitBehindAScan(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if path := request.URL.Path; path == "/rest/events" || path == "/rest/db/scan" {
			<-release
		}
		io.WriteString(response, `[]`)
	}))
	var opened atomic.Int32
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			opened.Add(1)
		}
	}
	server.Start()
	defer server.Close()
	defer close(release)
	client := newTestClient(t, server.URL)
	long, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	go client.Events(long, 0, 1, 60, nil)
	go client.Scan(long, "big", "")
	for opened.Load() < 2 {
		time.Sleep(time.Millisecond)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer time.AfterFunc(5*time.Second, stop).Stop()
	var wait sync.WaitGroup
	for range 20 {
		wait.Go(func() {
			var answer []any
			if err := client.get(ctx, "system/status", nil, &answer); err != nil {
				t.Error("a read waited for the scan:", err)
			}
		})
	}
	wait.Wait()
	if n := opened.Load(); n != 3 {
		t.Errorf("%d connections for the poll, a scan and 20 parallel reads, want 3", n)
	}
	for range 5 {
		wait.Go(func() {
			if err := client.SetFolderPaused(ctx, "other", true); err != nil {
				t.Error("a pause waited for the scan:", err)
			}
		})
	}
	wait.Wait()
	if n := opened.Load(); n != 8 {
		t.Errorf("%d connections after 5 parallel writes, want 8", n)
	}
}

// One request for all: what the user did not name, fields that the TUI does
// not know, and changes made elsewhere must survive it. Syncthing fills missing
// versioning parameters from the folder defaults on a PUT, so such a folder
// goes alone, with a PATCH.
func TestPauseAllSendsOnlyWhatChanges(t *testing.T) {
	t.Parallel()
	const none = `"versioning":{"type":"","params":{}}`
	const simple = `"versioning":{"type":"simple","params":{"keep":"7"}}`
	for name, test := range map[string]struct {
		kind     ResourceKind
		ids      []string
		current  string
		defaults string
		want     []string
	}{
		"folders": {ResourceFolder, []string{"a", "b", "gone"},
			`[{"id":"a","paused":false,"future":{"x":1.50},` + none + `},{"id":"b","paused":true},{"id":"new","paused":false}]`,
			`{` + none + `}`,
			[]string{`PUT folders [{"future":{"x":1.50},"id":"a","paused":true,` + none + `}]`}},
		"devices": {ResourceDevice, []string{"PEER"},
			`[{"deviceID":"PEER","paused":false},{"deviceID":"ME","paused":false}]`, "",
			[]string{`PUT devices [{"deviceID":"PEER","paused":true}]`}},
		"versioning in the defaults": {ResourceFolder, []string{"a", "b"},
			`[{"id":"a","paused":false,` + none + `},{"id":"b","paused":false,` + simple + `}]`,
			`{` + simple + `}`,
			[]string{`PUT folders [{"id":"b","paused":true,` + simple + `}]`, `PATCH folders/a {"paused":true}`}},
		"nothing to do": {ResourceFolder, []string{"b"}, `[{"id":"b","paused":true}]`, `{` + none + `}`, nil},
	} {
		var sent []string
		server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
			path := strings.TrimPrefix(request.URL.Path, "/rest/config/")
			switch {
			case request.Method != http.MethodGet:
				body, _ := io.ReadAll(request.Body)
				sent = append(sent, request.Method+" "+path+" "+strings.TrimSpace(string(body)))
			case path == "defaults/folder":
				_, _ = io.WriteString(response, test.defaults)
			default:
				_, _ = io.WriteString(response, test.current)
			}
		}))
		client := newTestClient(t, server.URL)
		if err := client.SetResourcesPaused(context.Background(), test.kind, test.ids, true); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		server.Close()
		if !slices.Equal(sent, test.want) {
			t.Errorf("%s: sent %q, want %q", name, sent, test.want)
		}
	}
}

// Syncthing reads a changed list over the old one: a device in the place of a
// removed one took over its encryption password.
func TestPatchedMembersNameEveryField(t *testing.T) {
	t.Parallel()
	bodies := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		bodies <- strings.TrimSpace(string(body))
	}))
	defer server.Close()
	fields := map[string]json.RawMessage{"devices": json.RawMessage(
		`[{"deviceID":"A","encryptionPassword":"mine","introducedBy":"B","future":1},{"deviceID":"C"}]`)}
	if err := newTestClient(t, server.URL).PatchResource(context.Background(), ResourceFolder, "docs", fields); err != nil {
		t.Fatal(err)
	}
	want := `{"devices":[{"deviceID":"A","encryptionPassword":"mine","future":1,"introducedBy":"B"},` +
		`{"deviceID":"C","encryptionPassword":"","introducedBy":""}]}`
	if got := <-bodies; got != want {
		t.Errorf("sent %s, want %s", got, want)
	}
}

func TestReadOnlyClientSendsNoChange(t *testing.T) {
	t.Parallel()
	var sent []string
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		sent = append(sent, request.Method)
		_, _ = response.Write([]byte("{}"))
	}))
	defer server.Close()
	client, err := NewClient(Target{Endpoint: server.URL, apiKey: "key", ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for name, change := range map[string]error{
		"scan": client.Scan(t.Context(), "docs", ""), "pause": client.SetFolderPaused(t.Context(), "docs", true),
		"delete": client.DeleteResource(t.Context(), ResourceFolder, "docs"), "restart": client.Restart(t.Context()),
	} {
		if !errors.Is(change, ErrReadOnly) {
			t.Errorf("%s: %v", name, change)
		}
	}
	if slices.ContainsFunc(sent, func(method string) bool { return method != http.MethodGet }) {
		t.Errorf("sent %q", sent)
	}
}
