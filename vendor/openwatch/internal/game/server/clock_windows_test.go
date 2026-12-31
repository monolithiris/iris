// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"syscall"
	"unsafe"
)

// clockAlreadyFine reports whether the system's timer interrupts come every millisecond or faster (NtQueryTimerResolution, in 100 ns).
func clockAlreadyFine() bool {
	var coarsest, finest, current uint32
	syscall.NewLazyDLL("ntdll.dll").NewProc("NtQueryTimerResolution").Call(
		uintptr(unsafe.Pointer(&coarsest)), uintptr(unsafe.Pointer(&finest)), uintptr(unsafe.Pointer(&current)))
	return current > 0 && current <= 10_000
}
