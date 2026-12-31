// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package audit

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// The test starts its own binary a second time. With auditHelper set to hold, that child opens the log at auditPath, says on
// stdout how that went, and keeps the log open until its stdin ends.
const (
	auditHelper = "AUDIT_TEST_HELPER"
	auditPath   = "AUDIT_TEST_PATH"
)

func TestMain(m *testing.M) {
	if os.Getenv(auditHelper) == "hold" {
		l, err := Open(os.Getenv(auditPath))
		if err != nil {
			os.Stdout.WriteString("error " + err.Error() + "\n")
			os.Exit(2)
		}
		os.Stdout.WriteString("held\n")
		_, _ = bufio.NewReader(os.Stdin).ReadByte()
		l.Close()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// Catches: a server that cannot start again after a crash, because its audit log counts as held.
// Oracle: Windows drops a process's file locks when the process ends; the test has two real processes.
func TestALogHeldByAnotherProcessIsFreedWhenThatProcessDies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), auditHelper+"=hold", auditPath+"="+path)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	outPipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start a second process: %v", err)
	}
	stop := func() {
		_ = cmd.Process.Kill()
		_ = in.Close()
		_ = cmd.Wait()
	}
	t.Cleanup(stop)
	out := bufio.NewReader(outPipe)
	if line, err := out.ReadString('\n'); err != nil || line != "held\n" {
		t.Fatalf("the other process said %q, %v, want held", line, err)
	}
	l, err := Open(path)
	if l != nil {
		l.Close()
	}
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("Open of a log another process holds = %v, want ErrBusy", err)
	}
	if n, err := Verify(path); n != 0 || err != nil {
		t.Fatalf("Verify while the other process holds it = %d, %v", n, err)
	}
	stop()
	var opened *Log
	for range 100 {
		if opened, err = Open(path); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("Open after the other process died = %v", err)
	}
	opened.Close()
}
