// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package casc

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"openwatch/internal/netowner"
)

// Running reports whether a game process uses this install. exeNames optionally restricts the check to specific
// executable basenames (for example, the user-selected client executable); when omitted, executables found directly
// under root and root/_retail_ are checked. An unreadable matching process is an error.
func Running(ctx context.Context, root string, exeNames ...string) (bool, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return false, err
	}
	want := installExeNames(abs, exeNames)
	if len(want) == 0 {
		return false, nil
	}
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, err
	}
	defer syscall.CloseHandle(snapshot) // Closing releases the read-only process snapshot.
	var entry syscall.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	err = syscall.Process32First(snapshot, &entry)
	for err == nil {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if matchesExeName(syscall.UTF16ToString(entry.ExeFile[:]), want) {
			process, err := netowner.Lookup(entry.ProcessID)
			if err != nil {
				return false, failf("cannot identify a running game process: %v", err)
			}
			rel, err := filepath.Rel(abs, process.Image)
			if err == nil && filepath.IsLocal(rel) {
				return true, nil
			}
		}
		err = syscall.Process32Next(snapshot, &entry)
	}
	if !errors.Is(err, syscall.ERROR_NO_MORE_FILES) {
		return false, err
	}
	return false, nil
}

func installExeNames(root string, explicit []string) []string {
	var out []string
	add := func(name string) {
		base := filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), `\`, "/"))
		if base == "" || base == "." || base == "/" {
			return
		}
		for _, seen := range out {
			if strings.EqualFold(seen, base) {
				return
			}
		}
		out = append(out, base)
	}
	for _, name := range explicit {
		add(name)
	}
	if len(out) > 0 {
		return out
	}
	for _, dir := range []string{root, filepath.Join(root, "_retail_")} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".exe") && !isHelperExe(e.Name()) {
				add(e.Name())
			}
		}
	}
	return out
}

func isHelperExe(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, "crashmailer") || strings.HasPrefix(lower, "blizzarderror") || strings.Contains(lower, "launcher")
}

func matchesExeName(candidate string, want []string) bool {
	for _, name := range want {
		if strings.EqualFold(candidate, name) {
			return true
		}
	}
	return false
}
