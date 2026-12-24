// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package launch

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeStarter records commands instead of running them: the real systemctl
// --user would reach the user's own Syncthing.
type fakeStarter struct {
	commands []string
	spawned  []string
	missing  []string // programs not in PATH
	failing  map[string]string
	exitsNow bool // the spawned Syncthing ends at once
}

func (f *fakeStarter) starter() Starter {
	return Starter{
		LookPath: func(name string) (string, error) {
			if slices.Contains(f.missing, name) {
				return "", errors.New("not found")
			}
			return "/usr/bin/" + name, nil
		},
		Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			line := strings.Join(append([]string{name}, args...), " ")
			f.commands = append(f.commands, line)
			if output, ok := f.failing[line]; ok {
				return []byte(output), errors.New("exit status 1")
			}
			return nil, nil
		},
		Spawn: func(name string, args ...string) (<-chan error, error) {
			f.spawned = append(f.spawned, strings.Join(append([]string{name}, args...), " "))
			exited := make(chan error, 1)
			if f.exitsNow {
				exited <- errors.New("exit status 1")
			}
			return exited, nil
		},
		Settle: 20 * time.Millisecond,
	}
}

func skipOffLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the user unit exists only on Linux")
	}
}

func TestStartUsesTheUserUnitWithoutEnablingIt(t *testing.T) {
	skipOffLinux(t)
	fake := &fakeStarter{}
	if err := fake.starter().Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []string{"systemctl --user cat syncthing.service", "systemctl --user start syncthing.service",
		"systemctl --user is-active syncthing.service"}
	if !slices.Equal(fake.commands, want) || len(fake.spawned) != 0 {
		t.Fatalf("commands %q, spawned %q", fake.commands, fake.spawned)
	}
}

func TestStartServesDetachedWithoutAUserUnit(t *testing.T) {
	for name, fake := range map[string]*fakeStarter{
		"no unit":      {failing: map[string]string{"systemctl --user cat syncthing.service": "No files found"}},
		"no systemctl": {missing: []string{"systemctl"}},
	} {
		if err := fake.starter().Start(context.Background()); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if want := []string{"/usr/bin/syncthing serve --no-browser"}; !slices.Equal(fake.spawned, want) {
			t.Fatalf("%s: spawned %q", name, fake.spawned)
		}
	}
}

func TestStartReportsWhyTheUnitDidNotStart(t *testing.T) {
	skipOffLinux(t)
	fake := &fakeStarter{failing: map[string]string{
		"systemctl --user start syncthing.service": "Job for syncthing.service failed.\nUnit syncthing.service is masked.",
	}}
	err := fake.starter().Start(context.Background())
	if err == nil || err.Error() != "Job for syncthing.service failed." {
		t.Fatalf("reason = %v, want the first line systemctl gives", err)
	}
}

func TestStartSaysWhenSyncthingStoppedRightAway(t *testing.T) {
	skipOffLinux(t)
	unit := &fakeStarter{failing: map[string]string{"systemctl --user is-active syncthing.service": "failed"}}
	served := &fakeStarter{exitsNow: true,
		failing: map[string]string{"systemctl --user cat syncthing.service": "No files found"}}
	for name, fake := range map[string]*fakeStarter{"unit": unit, "serve": served} {
		if err := fake.starter().Start(context.Background()); !errors.Is(err, ErrStoppedAtOnce) ||
			err.Error() != "It stopped right away." {
			t.Errorf("%s: reason = %v", name, err)
		}
	}
}

func TestNotInstalledIsSeenAndNotStarted(t *testing.T) {
	fake := &fakeStarter{missing: []string{"syncthing", "systemctl"}}
	starter := fake.starter()
	if starter.Installed() {
		t.Fatal("syncthing counted as installed")
	}
	if err := starter.Start(context.Background()); err == nil || len(fake.spawned) != 0 {
		t.Fatalf("started without syncthing: %v, %q", err, fake.spawned)
	}
}
