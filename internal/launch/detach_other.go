// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

//go:build !unix

package launch

import "os/exec"

func detach(*exec.Cmd) {}
