// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// physicalCores is how many cores the machine has, counting a core with two hardware threads once; 0 when the system does not say.
func physicalCores() int {
	found, _ := filepath.Glob("/sys/devices/system/cpu/cpu[0-9]*/topology/core_id")
	cores := map[string]bool{}
	for _, path := range found {
		core, err := os.ReadFile(path)
		if err != nil {
			return 0
		}
		pack, err := os.ReadFile(filepath.Join(filepath.Dir(path), "physical_package_id"))
		if err != nil {
			return 0
		}
		cores[strings.TrimSpace(string(pack))+"/"+strings.TrimSpace(string(core))] = true
	}
	return len(cores)
}

// physicalMemory is the machine's memory in bytes; 0 when it is not known.
func physicalMemory() uint64 {
	var info syscall.Sysinfo_t
	if syscall.Sysinfo(&info) != nil {
		return 0
	}
	return uint64(info.Totalram) * uint64(info.Unit)
}

// fineClock does nothing here: the clock already reads to the nanosecond.
func fineClock() error { return nil }

// setPriorityClass cannot here: the classes are Windows'.
func setPriorityClass(uint32) error { return errors.New("no priority classes here") }
