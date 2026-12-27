// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

//go:build !unix

package launch

import "os/exec"

func detach(*exec.Cmd) {}
