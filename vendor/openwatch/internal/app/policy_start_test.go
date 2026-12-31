// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/cleanpolicy"
	"openwatch/internal/signon"
)

type lineLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *lineLog) Infof(f string, a ...any) { l.add("", f, a) }
func (l *lineLog) Warnf(f string, a ...any) { l.add("! ", f, a) }
func (l *lineLog) add(m, f string, a []any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, m+fmt.Sprintf(f, a...))
}

// wait is the log's lines once there are n, failing after a few seconds.
func (l *lineLog) wait(t *testing.T, n int) []string {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		l.mu.Lock()
		got := append([]string(nil), l.lines...)
		l.mu.Unlock()
		if len(got) >= n {
			return got
		}
	}
	t.Fatalf("log %v, want %d lines", l.lines, n)
	return nil
}

func writePolicyFile(t *testing.T, root, rel, text string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestStartPolicyMakesItInTheBackgroundAndLogsWhichIsInForce: with an install the policy is made at start and the
// start line names the install's build, then the ready line its counts; an operator's file that fails to validate is a
// loud line saying launchers get no policy; with neither the check is said to be off.
func TestStartPolicyMakesItInTheBackgroundAndLogsWhichIsInForce(t *testing.T) {
	root := t.TempDir()
	writePolicyFile(t, root, ".build.info", "Branch!STRING:0|Active!DEC:1|Build Key!HEX:16|Version!STRING:0|Product!STRING:0\n"+
		"eu|1|0123456789abcdef0123456789abcdef|1.0.0.1|pro\n")
	writePolicyFile(t, root, "_retail_/app.exe", "exe")
	writePolicyFile(t, root, "data/casc/data/data.000", "data")
	local := t.TempDir()

	log := &lineLog{}
	src := cleanpolicy.NewSource(filepath.Join(local, cleanpolicy.FileName), root)
	startPolicy(log, src)
	got := log.wait(t, 2)
	if got[0] != "[serve] Clean-install check: made from the game install (build 1.0.0.1), hashing it in the background" ||
		got[1] != "[serve] Clean-install check ready: 1 code, 1 data by hash (0 by size only), 0 optional, build 1.0.0.1" {
		t.Fatalf("install: %q", got)
	}
	if raw, err := src.Bytes(); err != nil || !strings.Contains(string(raw), `"data":"hash"`) {
		t.Fatalf("bytes %s, %v", raw, err)
	}

	writePolicyFile(t, local, cleanpolicy.FileName, `{"version":3,"data":"hash","data_files":[{"path":"data/casc/data/data.000","size":4}]}`)
	log = &lineLog{}
	startPolicy(log, cleanpolicy.NewSource(filepath.Join(local, cleanpolicy.FileName), root))
	got = log.wait(t, 2)
	if !strings.HasPrefix(got[0], "[serve] Clean-install check: the operator's file ") ||
		!strings.HasPrefix(got[1], "! [serve] Clean-install check: the operator's file ") || !strings.Contains(got[1], "launchers get NO policy") {
		t.Fatalf("bad operator's file: %q", got)
	}

	log = &lineLog{}
	startPolicy(log, cleanpolicy.NewSource(filepath.Join(local, "none.json"), ""))
	if got := log.wait(t, 1); len(got) != 1 || got[0] != "[serve] Clean-install check: off: no operator's file and no game install, launchers skip the check" {
		t.Fatalf("none: %q", got)
	}
}

func TestPolicyOfReturnsPolicyAndTranslatesPending(t *testing.T) {
	root := t.TempDir()
	writePolicyFile(t, root, ".build.info", "Branch!STRING:0|Active!DEC:1|Build Key!HEX:16|Version!STRING:0|Product!STRING:0\n"+
		"eu|1|0123456789abcdef0123456789abcdef|1.0.0.1|pro\n")
	writePolicyFile(t, root, "_retail_/app.exe", "exe")
	writePolicyFile(t, root, "data/casc/data/data.000", "data")

	src := cleanpolicy.NewSource(filepath.Join(t.TempDir(), cleanpolicy.FileName), root)
	if policyOf(context.Background(), cleanpolicy.NewSource(filepath.Join(t.TempDir(), "missing.json"), "")) != nil {
		t.Fatal("policyOf with no source should return nil")
	}

	// With an already-canceled server context before hashing finishes, policyOf maps ErrPolicyPending to signon.ErrPolicyPending.
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	fn := policyOf(canceled, src)
	if _, err := fn("Alice"); err != nil && !errors.Is(err, signon.ErrPolicyPending) {
		t.Fatalf("canceled policyOf: got %v, want nil or signon.ErrPolicyPending", err)
	}

	// Once ready, policyOf returns the policy JSON.
	raw, err := policyOf(context.Background(), src)("Alice")
	if err != nil || !strings.Contains(string(raw), `"build":"1.0.0.1"`) {
		t.Fatalf("ready policyOf: %s, %v", raw, err)
	}
}
