// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package conflicts

import (
	"path"
	"strings"
	"testing"
)

// Conflict names come from other devices. Whatever they are, the original
// path found in them stays in the same directory, is shorter, and is not a
// conflict name itself.
func FuzzOriginalPathStaysInItsDirectory(f *testing.F) {
	for _, seed := range []string{
		"notes.sync-conflict-20261224-120000-ABCDEFG.txt",
		"a/b/report.sync-conflict-20260101-000000-ZZZZZZZ",
		"x.sync-conflict-20261224-120000-ABCDEFG.sync-conflict-20261224-120000-ABCDEFG.md",
		".sync-conflict-20261224-120000-ABCDEFG", "plain.txt", "", "/", "a//b.sync-conflict-1-2-3",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		if parent := Parent(value); strings.HasSuffix(parent, "/") {
			t.Fatalf("Parent(%q) = %q ends with a slash", value, parent)
		}
		original := OriginalPath(value)
		if original == "" {
			return
		}
		if path.Dir(original) != path.Dir(value) || len(original) >= len(value) {
			t.Fatalf("OriginalPath(%q) = %q left its directory or did not shorten", value, original)
		}
		if OriginalPath(original) != "" {
			t.Fatalf("OriginalPath(%q) = %q is a conflict name itself", value, original)
		}
	})
}
