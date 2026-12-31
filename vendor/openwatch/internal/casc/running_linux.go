// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package casc

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// procRoot is the process table. Tests point it at a fake tree.
var procRoot = "/proc"

// Running reports whether a game process uses this install. exeNames optionally restricts the check to specific
// executable basenames; when omitted, executables found directly under root and root/_retail_ are checked.
func Running(ctx context.Context, root string, exeNames ...string) (bool, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return false, err
	}
	abs = filepath.Clean(abs)
	want := installExeNamesLinux(abs, exeNames)
	if len(want) == 0 {
		return false, nil
	}
	procs, err := os.ReadDir(procRoot)
	if err != nil {
		return false, err
	}
	for _, proc := range procs {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if !isProcPID(proc.Name()) {
			continue
		}
		busy, err := linuxProcUsesInstall(proc.Name(), abs, want)
		if err != nil {
			return false, err
		}
		if busy {
			return true, nil
		}
	}
	return false, nil
}

func isProcPID(name string) bool {
	if name == "" {
		return false
	}
	for _, c := range name {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func installExeNamesLinux(root string, explicit []string) []string {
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
			if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".exe") && !isHelperExeLinux(e.Name()) {
				add(e.Name())
			}
		}
	}
	return out
}

func isHelperExeLinux(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, "crashmailer") || strings.HasPrefix(lower, "blizzarderror") || strings.Contains(lower, "launcher")
}

// matchesCommLinux compares /proc/<pid>/comm (truncated by Linux to TASK_COMM_LEN-1 = 15 bytes) against want.
func matchesCommLinux(comm string, want []string) bool {
	for _, name := range want {
		trunc := name
		if len(trunc) > 15 {
			trunc = trunc[:15]
		}
		if strings.EqualFold(comm, name) || strings.EqualFold(comm, trunc) {
			return true
		}
	}
	return false
}

func matchesExeNameLinux(candidate string, want []string) bool {
	for _, name := range want {
		if strings.EqualFold(candidate, name) {
			return true
		}
	}
	return false
}

// linuxProcUsesInstall reports whether pid is a game process for this install.
func linuxProcUsesInstall(pid, abs string, want []string) (bool, error) {
	comm, err := os.ReadFile(filepath.Join(procRoot, pid, "comm"))
	if err != nil {
		return false, nil
	}
	named := matchesCommLinux(strings.TrimSpace(string(comm)), want)
	path, mapErr := clientMapPath(pid, want)
	if path != "" && pathUnder(abs, path) {
		return true, nil
	}
	if !named {
		return false, nil
	}
	if path == "" {
		path, mapErr = clientCmdPath(pid, want)
	}
	if path == "" {
		if mapErr == nil {
			mapErr = errors.New("no image path")
		}
		return false, failf("cannot identify a running game process: %v", mapErr)
	}
	return pathUnder(abs, path), nil
}

func clientMapPath(pid string, want []string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(procRoot, pid, "maps"))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		path := mapsFilePath(line)
		if path != "" && matchesExeNameLinux(filepath.Base(path), want) {
			return filepath.Clean(path), nil
		}
	}
	return "", nil
}

func mapsFilePath(line string) string {
	rest := line
	for range 5 {
		rest = strings.TrimLeft(rest, " \t")
		sp := strings.IndexAny(rest, " \t")
		if sp < 0 {
			return ""
		}
		rest = rest[sp:]
	}
	return strings.TrimSpace(rest)
}

func clientCmdPath(pid string, want []string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(procRoot, pid, "cmdline"))
	if err != nil {
		return "", err
	}
	for _, arg := range strings.Split(string(raw), "\x00") {
		if arg == "" || !matchesExeNameLinux(filepath.Base(strings.ReplaceAll(arg, `\`, "/")), want) {
			continue
		}
		if u := unixFromWinePath(arg); u != "" {
			return filepath.Clean(u), nil
		}
	}
	return "", nil
}

// unixFromWinePath maps a Wine path to a Unix path when it is unambiguous (Z: is the host root).
func unixFromWinePath(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	if strings.HasPrefix(p, "/") {
		return p
	}
	if len(p) >= 2 && p[1] == ':' && (p[0] == 'Z' || p[0] == 'z') {
		rest := p[2:]
		if rest == "" {
			return "/"
		}
		if !strings.HasPrefix(rest, "/") {
			rest = "/" + rest
		}
		return rest
	}
	return ""
}

func pathUnder(root, path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, abs)
	return err == nil && filepath.IsLocal(rel)
}
