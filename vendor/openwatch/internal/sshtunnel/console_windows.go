// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build windows

package sshtunnel

import (
	"os/exec"
	"syscall"
)

// noConsole keeps the SSH client from opening a console window of its own when the launcher has none (OpenWatch
// Player): with the key the server sent it asks nothing, and closing that window would end the tunnel.
func noConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
