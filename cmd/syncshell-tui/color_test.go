// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"testing"

	"github.com/charmbracelet/colorprofile"
)

func TestResolveColorPolicy(t *testing.T) {
	t.Parallel()
	environment := []string{
		"TERM=xterm-256color", "COLORTERM=truecolor", "NO_COLOR=1",
	}
	tests := []struct {
		name    string
		value   string
		profile colorprofile.Profile
		force   bool
		locked  bool
	}{
		{"auto", "auto", colorprofile.TrueColor, false, false},
		{"always", "always", colorprofile.TrueColor, true, false},
		{"never", "never", colorprofile.ASCII, true, true},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			policy, err := resolveColorPolicy(test.value, environment)
			if err != nil {
				t.Fatal(err)
			}
			if policy.profile != test.profile || policy.force != test.force ||
				policy.locked != test.locked {
				t.Fatalf("policy = %#v", policy)
			}
		})
	}
}

func TestResolveColorPolicyRejectsUnknownMode(t *testing.T) {
	t.Parallel()
	if _, err := resolveColorPolicy("sometimes", nil); err == nil {
		t.Fatal("unknown color mode was accepted")
	}
}
