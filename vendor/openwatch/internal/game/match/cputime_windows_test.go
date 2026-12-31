// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// processCPU is the CPU time the test process has used so far, user and kernel, on every thread (round 36: the whole-mission
// check's budget is what the server costs the machine, not the wall clock, which another process's load stretches).
func processCPU() time.Duration {
	var created, exited, kernel, user syscall.Filetime
	h, err := syscall.GetCurrentProcess()
	if err != nil || syscall.GetProcessTimes(h, &created, &exited, &kernel, &user) != nil {
		return 0
	}
	return time.Duration(kernel.Nanoseconds() + user.Nanoseconds())
}

var (
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	threadCycles       = kernel32.NewProc("QueryThreadCycleTime")
	currentThread      = kernel32.NewProc("GetCurrentThread")
	cyclesPerNano      float64
	cyclesPerNanoOnce  sync.Once
	threadCyclesWorked = true
)

// cycles is the CPU cycles the calling OS thread has run (QueryThreadCycleTime: exact, where GetThreadTimes and
// GetProcessTimes count in 15.6 ms steps); false when the call fails.
func cycles() (uint64, bool) {
	h, _, _ := currentThread.Call()
	var n uint64
	if r, _, _ := threadCycles.Call(h, uintptr(unsafe.Pointer(&n))); r == 0 {
		return 0, false
	}
	return n, true
}

// threadTime runs f on the calling goroutine's OS thread and returns the CPU time that thread spent in it (round 36: a tick's
// own cost, which neither another process's load nor the match's background goroutines change); the wall time where the
// thread's cycles cannot be read. The cycles' rate is measured once, as the most cycles a nanosecond of three 20 ms spins.
func threadTime(f func()) time.Duration {
	cyclesPerNanoOnce.Do(func() {
		for i := 0; i < 3; i++ {
			c0, ok := cycles()
			t0 := time.Now()
			for time.Since(t0) < 20*time.Millisecond {
			}
			c1, ok1 := cycles()
			if !ok || !ok1 {
				threadCyclesWorked = false
				return
			}
			cyclesPerNano = max(cyclesPerNano, float64(c1-c0)/float64(time.Since(t0).Nanoseconds()))
		}
	})
	start := time.Now()
	c0, ok := cycles()
	f()
	c1, ok1 := cycles()
	if !ok || !ok1 || !threadCyclesWorked || cyclesPerNano == 0 {
		return time.Since(start)
	}
	return time.Duration(float64(c1-c0) / cyclesPerNano)
}
