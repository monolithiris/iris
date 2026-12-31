// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"os"
	"path/filepath"
	"testing"
)

// The memory limit is the least of the cgroup's and those above it, in both cgroup versions; no limit, or "max", is none.
func TestTheContainersMemoryLimitIsRead(t *testing.T) {
	put := func(root, rel, value string) {
		file := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(value+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const gb = 1 << 30
	v2 := t.TempDir()
	put(v2, "memory.max", "8589934592")                                // a container's own cgroup as the root (docker run --memory 8g)
	put(v2, "system.slice/memory.max", "max")                          // a level with no limit
	put(v2, "system.slice/openwatch.service/memory.max", "6442450944") // the process's own
	v1 := t.TempDir()
	put(v1, "memory/memory.limit_in_bytes", "4294967296")
	put(v1, "memory/docker/abc/memory.limit_in_bytes", "9223372036854771712") // none, as v1 writes it
	none := t.TempDir()
	put(none, "memory.max", "max")
	for _, c := range []struct {
		name, root, self string
		want             uint64
	}{
		{"v2, the process's own the least", v2, "0::/system.slice/openwatch.service\n", 6 * gb},
		{"v2, a level above the least", v2, "0::/system.slice\n", 8 * gb},
		{"v2, a namespace's root", v2, "0::/\n", 8 * gb},
		{"v2, a host path not mounted here", v2, "0::/docker/abc\n", 8 * gb},
		{"v1, the root's limit", v1, "12:pids:/docker/abc\n9:memory:/docker/abc\n", 4 * gb},
		{"v1, joined controllers", v1, "5:cpuacct,memory:/docker/abc\n", 4 * gb},
		{"no limit", none, "0::/\n", 0},
		{"no cgroup file", none, "", 0},
		{"no file system", filepath.Join(none, "gone"), "0::/\n", 0},
	} {
		if got := cgroupMemoryLimit(c.root, c.self); got != c.want {
			t.Errorf("%s: %d MB, want %d MB", c.name, got>>20, c.want>>20)
		}
	}
}
