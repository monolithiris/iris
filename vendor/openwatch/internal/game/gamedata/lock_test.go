// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package gamedata

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// A server killed while it makes the graph cache leaves its lock file, and the next start takes the lock at once (#183): with the
// file there, whatever process id is in it, and when the process that held it was killed.
func TestAKilledBuildersLockIsFree(t *testing.T) {
	path := filepath.Join(t.TempDir(), "graphs.json.gz.lock")
	if held := os.Getenv("OPENWATCH_TEST_LOCK"); held != "" { // the process to kill
		unlock, err := lockFile(held)
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		os.Stdout.WriteString("held\n")
		time.Sleep(time.Minute)
		return
	}
	if err := os.WriteFile(path, []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	unlock, err := lockFile(path)
	if err != nil {
		t.Fatalf("a lock file nobody holds: %v", err)
	}
	if _, err := lockFile(path); !errors.Is(err, errHeld) {
		t.Fatalf("a held lock taken twice: %v", err)
	}
	unlock()

	c := exec.Command(os.Args[0], "-test.run=^TestAKilledBuildersLockIsFree$")
	c.Env = append(os.Environ(), "OPENWATCH_TEST_LOCK="+path)
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer c.Process.Kill()
	if line, err := bufio.NewReader(out).ReadString('\n'); line != "held\n" {
		t.Fatalf("the holder said %q (%v)", line, err)
	}
	if _, err := lockFile(path); !errors.Is(err, errHeld) {
		t.Fatalf("another process's lock: %v", err)
	}
	c.Process.Kill()
	c.Wait()
	start := time.Now()
	unlock, err = lock(path)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	if waited := time.Since(start); waited > 2*time.Second {
		t.Fatalf("waited %v for a killed process's lock", waited)
	}
}
