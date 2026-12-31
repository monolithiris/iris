// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !windows

package match

import (
	"syscall"
	"time"
)

// processCPU is the CPU time the test process has used so far, user and kernel, on every thread.
func processCPU() time.Duration {
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil {
		return 0
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}

// threadTime runs f and returns the wall time it took (the thread's own CPU time is read on Windows only).
func threadTime(f func()) time.Duration {
	start := time.Now()
	f()
	return time.Since(start)
}
