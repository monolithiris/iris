// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"syscall"
	"time"
	"unsafe"
)

// precise is a reading of the performance counter (QueryPerformanceCounter, a tenth of a microsecond on this machine). time.Now
// reads the interrupt time, which moves in steps of a millisecond after server.FineClock and of up to 10 ms without, and a paced
// tick starts just after a step (its wait ends on a timer interrupt): a tick shorter than a step read short. #509's 60 s fight
// read a mean of 3.15 ms on time.Now and 5.37 ms here (2026-12-20); its CPU profile had 5.5 ms of CPU a tick.
type precise int64

var (
	kernel32  = syscall.NewLazyDLL("kernel32.dll")
	counter   = kernel32.NewProc("QueryPerformanceCounter")
	frequency = func() int64 {
		var f int64
		kernel32.NewProc("QueryPerformanceFrequency").Call(uintptr(unsafe.Pointer(&f)))
		return f
	}()
)

func preciseNow() precise {
	var c int64
	counter.Call(uintptr(unsafe.Pointer(&c)))
	return precise(c)
}

// since is the time from p to now.
func (p precise) since() time.Duration {
	d := int64(preciseNow() - p)
	return time.Duration(d/frequency*int64(time.Second) + d%frequency*int64(time.Second)/frequency)
}
