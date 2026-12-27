// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package filetree

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIgnorePatterns(t *testing.T) {
	root := t.TempDir()
	for name, text := range map[string]string{
		".stignore": "// a comment\n!/keep/*.log\n*.log\ninside/\n/build\nnode_modules\n(?d)(?i)thumbs.DB\n" +
			"photos/**/raw\ncache-?\n[ab]x\n{one,two}.txt\nwith\\*star\n#include more/rules\n",
		"more/rules": "included\n",
	} {
		path := filepath.Join(root, name)
		_ = os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	patterns := ReadPatterns(root)
	for path, want := range map[string]bool{
		"a.log": true, "deep/a.log": true, "keep/a.log": false, "keep/sub/a.log": true, "alog": false,
		"build": true, "build/x/y": true, "sub/build": false, "builder": false,
		"node_modules": true, "a/node_modules/b": true, "node_modules2": false,
		"Thumbs.db": true, "x/THUMBS.DB": true,
		"photos/2026/raw": true, "photos/2026/may/raw/1": true, "photos/raw2": false,
		"cache-1": true, "cache-12": false, "cache-/": false,
		"inside": false, "inside/x": true, "a/inside/x/y": true,
		"ax": true, "cx": false, "one.txt": true, "two.txt": true, "three.txt": false,
		"with*star": true, "withXstar": false, "x/included": true, "more/rules": false,
	} {
		if got := patterns.Ignore(path); got != want {
			t.Errorf("%q: ignored = %v", path, got)
		}
	}
}
