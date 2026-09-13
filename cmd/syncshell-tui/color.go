// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/colorprofile"
)

type colorPolicy struct {
	profile colorprofile.Profile
	force   bool
	locked  bool
}

func resolveColorPolicy(value string, environment []string) (colorPolicy, error) {
	profile := preferredColorProfile(environment)
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "auto":
		return colorPolicy{profile: profile}, nil
	case "always":
		return colorPolicy{profile: profile, force: true}, nil
	case "never":
		return colorPolicy{profile: colorprofile.ASCII, force: true, locked: true}, nil
	default:
		return colorPolicy{}, fmt.Errorf(
			"invalid color mode %q: use auto, always, or never", value)
	}
}

func preferredColorProfile(environment []string) colorprofile.Profile {
	filtered := make([]string, 0, len(environment)+1)
	for _, variable := range environment {
		name, _, _ := strings.Cut(variable, "=")
		if name != "NO_COLOR" && name != "CLICOLOR_FORCE" {
			filtered = append(filtered, variable)
		}
	}
	filtered = append(filtered, "CLICOLOR_FORCE=1")
	profile := colorprofile.Env(filtered)
	if profile <= colorprofile.ASCII {
		return colorprofile.ANSI
	}
	return profile
}
