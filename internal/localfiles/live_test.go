// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package localfiles

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func TestDisposableDaemonHostVerification(t *testing.T) {
	configPath := os.Getenv("SYNCSHELL_TUI_TEST_CONFIG")
	if configPath == "" {
		t.Skip("SYNCSHELL_TUI_TEST_CONFIG is not set")
	}
	root := filepath.Dir(filepath.Dir(configPath))
	if info, err := os.Stat(filepath.Join(root, ".syncshell-port-fixture")); err != nil || !info.Mode().IsRegular() {
		t.Fatal("live local-file test requires a disposable fixture")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	target, err := syncthing.Discover(ctx, syncthing.DiscoveryOptions{ConfigPath: configPath})
	if err != nil {
		t.Fatal(err)
	}
	client, err := syncthing.NewClient(target)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	capabilities := Verify(ctx, client)
	if !capabilities.Restore {
		t.Fatalf("host verification failed: %s", capabilities.Reason)
	}
	testIndexedConflictRestore(t, ctx, client)
}

func testIndexedConflictRestore(t *testing.T, ctx context.Context, client *syncthing.Client) {
	t.Helper()
	snapshot, err := client.Hydrate(ctx, nil)
	if err != nil || len(snapshot.Config.Folders) == 0 {
		t.Fatalf("hydrate conflict fixture: %v", err)
	}
	folder := snapshot.Config.Folders[0]
	conflictName := "live.sync-conflict-20260909-120000-ABCDEFG.txt"
	conflictPath := filepath.Join(folder.Path, conflictName)
	if err := os.WriteFile(conflictPath, []byte("restore me"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Remove(conflictPath)
		_ = os.Remove(filepath.Join(folder.Path, "live.txt"))
	})
	if err := client.Scan(ctx, folder.ID, ""); err != nil {
		t.Fatal(err)
	}
	group := waitForConflict(t, ctx, client, folder)
	if group.Current != nil || len(group.Copies) != 1 || !group.Copies[0].Available {
		t.Fatalf("indexed conflict = %#v", group)
	}
	if err := Restore(folder.Path, snapshot.System.Tilde, group, group.Copies[0]); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(filepath.Join(folder.Path, "live.txt"))
	if err != nil || string(contents) != "restore me" {
		t.Fatalf("restored contents = %q, %v", contents, err)
	}
}

func waitForConflict(
	t *testing.T,
	ctx context.Context,
	client *syncthing.Client,
	folder syncthing.Folder,
) conflicts.Group {
	t.Helper()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		result := conflicts.List(ctx, client, []syncthing.Folder{folder})
		if len(result.Errors) > 0 {
			t.Fatalf("conflict discovery: %v", result.Errors)
		}
		if len(result.Groups) > 0 {
			return result.Groups[0]
		}
		select {
		case <-ctx.Done():
			t.Fatal("conflict did not reach the index")
		case <-ticker.C:
		}
	}
}
