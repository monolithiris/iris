// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"encoding/binary"
	"errors"
	"syscall"
	"unsafe"
)

// physicalCores is how many cores the machine has, counting a core with two hardware threads once; 0 when the system does not say.
func physicalCores() int {
	const relationProcessorCore = 0
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetLogicalProcessorInformationEx")
	if proc.Find() != nil {
		return 0
	}
	var size uint32
	proc.Call(relationProcessorCore, 0, uintptr(unsafe.Pointer(&size)))
	if size == 0 {
		return 0
	}
	buf := make([]byte, size)
	if ok, _, _ := proc.Call(relationProcessorCore, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); ok == 0 {
		return 0
	}
	cores := 0
	for rest := buf[:size]; len(rest) >= 8; cores++ { // each entry starts with its relationship and its size
		entry := binary.LittleEndian.Uint32(rest[4:8])
		if entry == 0 || int(entry) > len(rest) {
			return 0
		}
		rest = rest[entry:]
	}
	return cores
}

// physicalMemory is the machine's memory in bytes, by GlobalMemoryStatusEx; 0 when it is not known.
func physicalMemory() uint64 {
	var status struct {
		length, load uint32
		total        uint64
		rest         [6]uint64
	}
	status.length = uint32(unsafe.Sizeof(status))
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")
	if proc.Find() != nil {
		return 0
	}
	if ok, _, _ := proc.Call(uintptr(unsafe.Pointer(&status))); ok == 0 {
		return 0
	}
	return status.total
}

// fineClock asks Windows for a timer interrupt every millisecond while the process runs (timeBeginPeriod; the process's own
// request, given back when it ends). time.Now reads the interrupt time, which otherwise moved in steps of up to 10 ms
// (MEASURED 2026-12-19, Ryzen 9955HX3D, Windows 11: 120 steps in 300 ms, the largest 10.1 ms; with it 326, the largest 1.5 ms).
// A link's round trips (sampleRoundTrip), and so its rewind limit and latency floor, and every tick and wait the server
// times were off by as much.
func fineClock() error {
	// Windows 11 may leave a process's request out while no window of its own shows (it throttles the timer resolution of such a
	// process); the server opts out (SetProcessInformation ProcessPowerThrottling, PROCESS_POWER_THROTTLING_IGNORE_TIMER_RESOLUTION
	// in the control mask, not in the state mask). An older system has no such class, and honours the request anyway.
	throttling := struct{ version, controlMask, stateMask uint32 }{1, 0x4, 0}
	if set := syscall.NewLazyDLL("kernel32.dll").NewProc("SetProcessInformation"); set.Find() == nil {
		const currentProcess, processPowerThrottling = ^uintptr(0), 4
		set.Call(currentProcess, processPowerThrottling, uintptr(unsafe.Pointer(&throttling)), unsafe.Sizeof(throttling))
	}
	proc := syscall.NewLazyDLL("winmm.dll").NewProc("timeBeginPeriod")
	if err := proc.Find(); err != nil {
		return err
	}
	if r, _, _ := proc.Call(1); r != 0 { // TIMERR_NOCANDO
		return errors.New("timeBeginPeriod(1) refused")
	}
	return nil
}

// setPriorityClass puts this process in a CPU priority class (SetPriorityClass).
func setPriorityClass(class uint32) error {
	self, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentProcess").Call()
	if ok, _, err := syscall.NewLazyDLL("kernel32.dll").NewProc("SetPriorityClass").Call(self, uintptr(class)); ok == 0 {
		return err
	}
	return nil
}
