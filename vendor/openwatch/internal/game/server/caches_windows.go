// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"encoding/binary"
	"syscall"
	"unsafe"
)

// lastLevelCaches are the machine's level 3 caches; none when the system does not say, or on a machine with more than one processor group
// (over 64 logical processors), which one thread's mask does not reach.
func lastLevelCaches() []cache {
	const relationCache = 2
	var out []cache
	for rest := processorInformation(relationCache); len(rest) > 0; { // a CACHE_RELATIONSHIP follows the relationship and the size
		entry := binary.LittleEndian.Uint32(rest[4:8])
		if level, group := rest[8], binary.LittleEndian.Uint16(rest[48:50]); level == 3 {
			if group != 0 {
				return nil
			}
			out = append(out, cache{cpus: cpuSet{binary.LittleEndian.Uint64(rest[40:48])}, size: int(binary.LittleEndian.Uint32(rest[12:16]))})
		}
		rest = rest[entry:]
	}
	return out
}

// processorInformation is what GetLogicalProcessorInformationEx says of a relationship: entries of at least 48 bytes that fill it, each
// starting with its relationship and its size, 4 bytes each. Nil when it says nothing or an entry does not fit.
func processorInformation(relationship uintptr) []byte {
	const atLeast = 48 // a core of one group; a cache's entry is longer
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetLogicalProcessorInformationEx")
	if proc.Find() != nil {
		return nil
	}
	var size uint32
	proc.Call(relationship, 0, uintptr(unsafe.Pointer(&size)))
	if size == 0 {
		return nil
	}
	buf := make([]byte, size)
	if ok, _, _ := proc.Call(relationship, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); ok == 0 {
		return nil
	}
	buf = buf[:size]
	for rest := buf; len(rest) > 0; {
		if len(rest) < atLeast {
			return nil
		}
		entry := binary.LittleEndian.Uint32(rest[4:8])
		if entry < atLeast || int(entry) > len(rest) {
			return nil
		}
		rest = rest[entry:]
	}
	return buf
}

// coreCPUs are each core's logical processors, in the machine's order; none when the system does not say, or on a machine with more than
// one processor group (lastLevelCaches).
func coreCPUs() []cpuSet {
	const relationProcessorCore = 0
	var out []cpuSet
	for rest := processorInformation(relationProcessorCore); len(rest) > 0; { // a PROCESSOR_RELATIONSHIP follows the relationship and the size
		entry := binary.LittleEndian.Uint32(rest[4:8])
		if group := binary.LittleEndian.Uint16(rest[40:42]); group != 0 {
			return nil
		}
		out = append(out, cpuSet{binary.LittleEndian.Uint64(rest[32:40])})
		rest = rest[entry:]
	}
	return out
}

// allowedCPUs are the processors this process may use.
func allowedCPUs() cpuSet {
	var own, system uintptr
	kernel := syscall.NewLazyDLL("kernel32.dll")
	self, _, _ := kernel.NewProc("GetCurrentProcess").Call()
	if ok, _, _ := kernel.NewProc("GetProcessAffinityMask").Call(self, uintptr(unsafe.Pointer(&own)), uintptr(unsafe.Pointer(&system))); ok == 0 {
		return cpuSet{}
	}
	return cpuSet{uint64(own)}
}

// setThreadCPUs has the calling thread run on cpus alone.
func setThreadCPUs(cpus cpuSet) error {
	kernel := syscall.NewLazyDLL("kernel32.dll")
	self, _, _ := kernel.NewProc("GetCurrentThread").Call()
	if was, _, err := kernel.NewProc("SetThreadAffinityMask").Call(self, uintptr(cpus[0])); was == 0 {
		return err
	}
	return nil
}

// setThreadFirst puts the calling thread one step above the process's others, or back among them.
func setThreadFirst(on bool) error {
	const normal, aboveNormal = 0, 1
	priority := uintptr(normal)
	if on {
		priority = aboveNormal
	}
	kernel := syscall.NewLazyDLL("kernel32.dll")
	self, _, _ := kernel.NewProc("GetCurrentThread").Call()
	if ok, _, err := kernel.NewProc("SetThreadPriority").Call(self, priority); ok == 0 {
		return err
	}
	return nil
}

// setProcessCPUs has every thread of the process, one put on processors of its own too, run on cpus alone.
func setProcessCPUs(cpus cpuSet) error {
	kernel := syscall.NewLazyDLL("kernel32.dll")
	self, _, _ := kernel.NewProc("GetCurrentProcess").Call()
	if ok, _, err := kernel.NewProc("SetProcessAffinityMask").Call(self, uintptr(cpus[0])); ok == 0 {
		return err
	}
	return nil
}
