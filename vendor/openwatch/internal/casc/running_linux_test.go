// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package casc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxRunningFindsMappedOverwatch(t *testing.T) {
	dir := t.TempDir()
	install := filepath.Join(dir, "game")
	if err := os.MkdirAll(install, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(install, "Overwatch.exe")
	if err := os.WriteFile(exe, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	proc := filepath.Join(dir, "proc", "42")
	if err := os.MkdirAll(proc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proc, "comm"), []byte("Overwatch.exe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	maps := "00400000-00500000 r-xp 00000000 00:00 0 " + exe + "\n"
	if err := os.WriteFile(filepath.Join(proc, "maps"), []byte(maps), 0o644); err != nil {
		t.Fatal(err)
	}

	old := procRoot
	procRoot = filepath.Join(dir, "proc")
	t.Cleanup(func() { procRoot = old })

	busy, err := Running(context.Background(), install)
	if err != nil {
		t.Fatal(err)
	}
	if !busy {
		t.Fatal("mapped Overwatch.exe under the install was not detected")
	}
	other := filepath.Join(dir, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	busy, err = Running(context.Background(), other)
	if err != nil {
		t.Fatal(err)
	}
	if busy {
		t.Fatal("Overwatch for another install was reported busy")
	}
}

func TestLinuxRunningReadsWineZCmdline(t *testing.T) {
	dir := t.TempDir()
	install := filepath.Join(dir, "game")
	if err := os.MkdirAll(install, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(install, "Overwatch.exe")
	if err := os.WriteFile(exe, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	proc := filepath.Join(dir, "proc", "7")
	if err := os.MkdirAll(proc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proc, "comm"), []byte("Overwatch.exe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proc, "maps"), []byte("00400000-00500000 r--p 00000000 00:00 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wine := `Z:` + strings.ReplaceAll(exe, `/`, `\`)
	if err := os.WriteFile(filepath.Join(proc, "cmdline"), []byte(wine+"\x00"), 0o644); err != nil {
		t.Fatal(err)
	}

	old := procRoot
	procRoot = filepath.Join(dir, "proc")
	t.Cleanup(func() { procRoot = old })

	busy, err := Running(context.Background(), install)
	if err != nil {
		t.Fatal(err)
	}
	if !busy {
		t.Fatal("Z: cmdline Overwatch.exe under the install was not detected")
	}
}

func TestLinuxRunningDetectsRenamedClientExecutable(t *testing.T) {
	dir := t.TempDir()
	install := filepath.Join(dir, "game")
	if err := os.MkdirAll(install, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(install, "CustomClient.exe")
	if err := os.WriteFile(exe, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	proc := filepath.Join(dir, "proc", "99")
	if err := os.MkdirAll(proc, 0o755); err != nil {
		t.Fatal(err)
	}
	// Linux truncates /proc/<pid>/comm to 15 bytes (TASK_COMM_LEN-1); "CustomClient.exe" is 16 bytes -> "CustomClient.ex".
	if err := os.WriteFile(filepath.Join(proc, "comm"), []byte("CustomClient.ex\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	maps := "00400000-00500000 r-xp 00000000 00:00 0 " + exe + "\n"
	if err := os.WriteFile(filepath.Join(proc, "maps"), []byte(maps), 0o644); err != nil {
		t.Fatal(err)
	}

	old := procRoot
	procRoot = filepath.Join(dir, "proc")
	t.Cleanup(func() { procRoot = old })

	busy, err := Running(context.Background(), install, "CustomClient.exe")
	if err != nil {
		t.Fatal(err)
	}
	if !busy {
		t.Fatal("renamed client executable under the install was not detected")
	}
}
