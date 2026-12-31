// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// containerMemory is the memory limit of the process's cgroup, a container's, in bytes; 0 for none, and on a system with no cgroups.
func containerMemory() uint64 {
	self, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return 0
	}
	return cgroupMemoryLimit("/sys/fs/cgroup", string(self))
}

// cgroupMemoryLimit is the least memory limit of the process's cgroup and the cgroups above it, in bytes; 0 for none. self is
// /proc/self/cgroup and root where the cgroup file system is mounted (/sys/fs/cgroup). A container's limit (docker run --memory) is a
// limit of its cgroup: the machine's memory says nothing of it, and the kernel ends the process past it.
func cgroupMemoryLimit(root, self string) uint64 {
	var least uint64
	for line := range strings.Lines(self) {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(parts) != 3 {
			continue
		}
		dir, file := "", ""
		switch {
		case parts[0] == "0" && parts[1] == "": // cgroup v2: one tree
			dir, file = root, "memory.max"
		case strings.Contains(","+parts[1]+",", ",memory,"): // cgroup v1: the memory controller's tree
			dir, file = filepath.Join(root, "memory"), "memory.limit_in_bytes"
		default:
			continue
		}
		// A container with a cgroup namespace of its own sees its cgroup as the root, though the path named can be the host's, so each
		// level up to the root is read, and a level not there is passed over.
		for at := path.Clean("/" + parts[2]); ; at = path.Dir(at) {
			if limit := readLimit(filepath.Join(dir, filepath.FromSlash(at), file)); limit > 0 && (least == 0 || limit < least) {
				least = limit
			}
			if at == "/" {
				break
			}
		}
	}
	return least
}

// readLimit is a cgroup's memory limit file, 0 for none: "max" in cgroup v2, a figure near 2^63 in v1, or no file.
func readLimit(file string) uint64 {
	data, err := os.ReadFile(file)
	if err != nil {
		return 0
	}
	n, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
	if err != nil || n >= 1<<60 {
		return 0
	}
	return n
}
