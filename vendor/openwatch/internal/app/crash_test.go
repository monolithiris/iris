// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"openwatch/internal/logx"
)

// Catches: a crash that says nothing once the console is gone. The test's own binary crashes in a process of its own.
func TestACrashLeavesItsRecordBesideTheLog(t *testing.T) {
	const asked = "OPENWATCH_TEST_CRASH_LOG"
	if logFile := os.Getenv(asked); logFile != "" {
		KeepCrashes(logFile, logx.New(io.Discard))
		panic("the record of this crash")
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run", "^TestACrashLeavesItsRecordBesideTheLog$")
	cmd.Env = append(os.Environ(), asked+"="+filepath.Join(dir, "openwatch.log"))
	if err := cmd.Run(); err == nil {
		t.Fatal("the process did not crash")
	}
	got, err := os.ReadFile(filepath.Join(dir, "crash.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "the record of this crash") {
		t.Fatalf("crash.log holds %q", got)
	}
}
