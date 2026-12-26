// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

//go:build linux

package launch

import (
	"os"
	"path/filepath"
	"testing"
)

// onlyPrograms puts stand-ins into an otherwise empty PATH, so that no test
// reaches the real systemctl or Syncthing. They log how they are called.
func onlyPrograms(t *testing.T, programs map[string]string) (calls func() string) {
	t.Helper()
	bin := t.TempDir()
	log := filepath.Join(bin, "log")
	for name, body := range programs {
		script := "#!/bin/sh\necho " + name + " \"$@\" >> " + log + "\n" + body + "\n"
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	return func() string { text, _ := os.ReadFile(log); return string(text) }
}

func TestStartUsesTheServiceOrStartsSyncthingItself(t *testing.T) {
	const cat, start = "systemctl --user cat syncthing.service\n", "systemctl --user start syncthing.service\n"
	const serve = "syncthing serve --no-browser\n"
	noService := `exit 1`
	for name, test := range map[string]struct {
		systemctl, syncthing, calls, reason string
	}{
		"service":          {"exit 0", "exit 0", cat + start, ""},
		"service fails":    {`[ "$2" = cat ] || { echo "Unit is masked."; echo more; exit 1; }`, "", cat + start, "Unit is masked."},
		"no service":       {noService, "exec /bin/sleep 5", cat + serve, ""},
		"stops right away": {noService, "exit 0", cat + serve, "It stopped right away."},
	} {
		t.Run(name, func(t *testing.T) {
			calls := onlyPrograms(t, map[string]string{"systemctl": test.systemctl, "syncthing": test.syncthing})
			reason := ""
			if err := Start(); err != nil {
				reason = err.Error()
			}
			if reason != test.reason || calls() != test.calls {
				t.Errorf("reason %q, want %q; called:\n%s", reason, test.reason, calls())
			}
		})
	}
}

func TestInstalled(t *testing.T) {
	onlyPrograms(t, nil)
	if Installed() {
		t.Error("found syncthing in an empty PATH")
	}
	onlyPrograms(t, map[string]string{"syncthing": ""})
	if !Installed() {
		t.Error("did not find syncthing in PATH")
	}
}
