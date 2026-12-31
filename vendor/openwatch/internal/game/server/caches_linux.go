// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

// lastLevelCaches are the machine's level 3 caches; none when the system does not say.
func lastLevelCaches() []cache {
	found, _ := filepath.Glob("/sys/devices/system/cpu/cpu[0-9]*/cache/index3/shared_cpu_list")
	seen := map[cpuSet]bool{}
	var out []cache
	for _, path := range found { // every processor names its cache
		list, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		cpus := parseCPUList(strings.TrimSpace(string(list)))
		if seen[cpus] {
			continue
		}
		seen[cpus] = true
		size, _ := os.ReadFile(filepath.Join(filepath.Dir(path), "size")) // "32768K"
		kb, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(string(size)), "K"))
		out = append(out, cache{cpus: cpus, size: kb << 10})
	}
	return out
}

// coreCPUs are each core's logical processors, in the order of their numbers; none when the system does not say.
func coreCPUs() []cpuSet {
	seen := map[cpuSet]bool{}
	var out []cpuSet
	for cpu := range len(cpuSet{}) * 64 {
		list, err := os.ReadFile("/sys/devices/system/cpu/cpu" + strconv.Itoa(cpu) + "/topology/thread_siblings_list")
		if err != nil {
			continue // no such processor, or one that is off
		}
		if core := parseCPUList(strings.TrimSpace(string(list))); !seen[core] {
			seen[core] = true
			out = append(out, core)
		}
	}
	return out
}

// allowedCPUs are the processors this process may use.
func allowedCPUs() cpuSet {
	var cpus cpuSet
	if _, _, e := syscall.RawSyscall(syscall.SYS_SCHED_GETAFFINITY, 0, unsafe.Sizeof(cpus), uintptr(unsafe.Pointer(&cpus))); e != 0 {
		return cpuSet{}
	}
	return cpus
}

// setThreadCPUs has the calling thread run on cpus alone.
func setThreadCPUs(cpus cpuSet) error {
	if _, _, e := syscall.RawSyscall(syscall.SYS_SCHED_SETAFFINITY, 0, unsafe.Sizeof(cpus), uintptr(unsafe.Pointer(&cpus))); e != 0 {
		return e
	}
	return nil
}

// setThreadFirst does nothing: a thread goes before others only with rights a server does not have (a negative nice value).
func setThreadFirst(bool) error { return nil }

// setProcessCPUs has every thread of the process, one put on processors of its own too, run on cpus alone. A thread takes its maker's
// processors, so the threads are gone through until none is new.
func setProcessCPUs(cpus cpuSet) error {
	done := map[string]bool{}
	for fresh := true; fresh; {
		fresh = false
		threads, err := os.ReadDir("/proc/self/task")
		if err != nil {
			return err
		}
		for _, t := range threads {
			id, err := strconv.Atoi(t.Name())
			if err != nil || done[t.Name()] {
				continue
			}
			done[t.Name()], fresh = true, true
			if _, _, e := syscall.RawSyscall(syscall.SYS_SCHED_SETAFFINITY, uintptr(id), unsafe.Sizeof(cpus), uintptr(unsafe.Pointer(&cpus))); e != 0 && e != syscall.ESRCH {
				return e
			}
		}
	}
	return nil
}
