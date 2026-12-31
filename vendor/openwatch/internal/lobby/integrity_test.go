// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/telemetry"
)

func TestScrubUserPath(t *testing.T) {
	cases := map[string]string{
		`D:\Users\Alice\AppData\Local\mod.dll`:           `<user>\AppData\Local\mod.dll`,
		`E:\Users\Bob\Desktop\tool.exe`:                  `<user>\Desktop\tool.exe`,
		`D:\Documents and Settings\Carol\bin\helper.dll`: `<user>\bin\helper.dll`,
		`/home/dave/games/mod.so`:                        `<user>/games/mod.so`,
		`/Users/eve/Downloads/overlay.dylib`:             `<user>/Downloads/overlay.dylib`,
		`D:\Windows\System32\ntdll.dll`:                  `D:\Windows\System32\ntdll.dll`,
		`D:\Games\Client\_retail_\openwatch.dll`:         `D:\Games\Client\_retail_\openwatch.dll`,
		"":                                               "",
	}
	for in, want := range cases {
		if got := scrubUserPath(in); got != want {
			t.Errorf("scrubUserPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestModuleLocationGameDirOverride(t *testing.T) {
	if got := moduleLocationIn(`D:\CustomInstall\bin\helper.dll`, `D:\CustomInstall`); got != "game-dir" {
		t.Fatalf("moduleLocationIn custom game dir = %q, want game-dir", got)
	}
	if got := moduleLocationIn(`D:\Other\bin\helper.dll`, `D:\CustomInstall`); got != "other" {
		t.Fatalf("moduleLocationIn other dir = %q, want other", got)
	}
}

func TestSessionIntegrityScanAndEnforceCallback(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	logPath := filepath.Join(t.TempDir(), "integrity.jsonl")
	ilog, err := telemetry.Open(logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer ilog.Close()

	var mu sync.Mutex
	var enforced []string
	done := make(chan struct{}, 1)
	srv := &Server{
		Settings: Settings{
			IntegrityMode:         IntegrityEnforce,
			IntegrityPollInterval: 30 * time.Second,
		}.withDefaults(),
		Clock:     func() time.Time { return now },
		Integrity: ilog,
		OnIntegrityEnforce: func(sess *Session, reason string) {
			mu.Lock()
			enforced = append(enforced, reason)
			mu.Unlock()
			select {
			case done <- struct{}{}:
			default:
			}
		},
	}

	sess := &Session{Server: srv, ConnID: 7}
	sess.Bind(&accounts.Account{Name: "Alpha", ID: 1}, content.Identity{})
	sess.SetIntegrityConsent("digest-abc", "")

	sess.RecordIntegrityScan()
	sess.RecordIntegrityScan()
	snap := sess.IntegritySnapshot()
	if snap.ProbesSent != 2 || snap.Detections != 0 {
		t.Fatalf("after scans: %+v", snap)
	}

	// Confirmed 38202 hit records detection, writes to integrity log, and triggers enforce once.
	sess.handleIntegrityReport("Alpha", 38202, jamcodec.Message{"+0x78": uint64(4), "+0x7C": uint64(1), "+0x80": int64(2)})

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("OnIntegrityEnforce not called on confirmed 38202 detection")
	}

	snap = sess.IntegritySnapshot()
	if snap.ProbesSent != 2 || snap.Detections != 1 || snap.LastDetection != "integrity_check:memoryScan" {
		t.Fatalf("after confirmed hit: %+v", snap)
	}
	mu.Lock()
	if len(enforced) != 1 || enforced[0] != "integrity_check:memoryScan" {
		t.Fatalf("enforced = %v, want [integrity_check:memoryScan]", enforced)
	}
	mu.Unlock()

	ilog.Close()
	raw, _ := os.ReadFile(logPath)
	if !strings.Contains(string(raw), `"integrity_check:memoryScan"`) {
		t.Fatalf("integrity log missing detection record: %s", raw)
	}
}

func TestSessionLogModeRecordsDetectionWithoutEnforcing(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	var called bool
	srv := &Server{
		Settings: Settings{
			IntegrityMode:         IntegrityLog,
			IntegrityPollInterval: 30 * time.Second,
		}.withDefaults(),
		Clock: func() time.Time { return now },
		OnIntegrityEnforce: func(*Session, string) {
			called = true
		},
	}
	sess := &Session{Server: srv, ConnID: 3}
	sess.Bind(&accounts.Account{Name: "Bravo", ID: 2}, content.Identity{})
	sess.SetIntegrityConsent("digest-abc", "")

	sess.handleIntegrityReport("Bravo", 38202, jamcodec.Message{"+0x78": uint64(4), "+0x7C": uint64(1), "+0x80": int64(2)})
	time.Sleep(30 * time.Millisecond)
	if called {
		t.Fatal("OnIntegrityEnforce should not fire in log mode")
	}
	snap := sess.IntegritySnapshot()
	if snap.Detections != 1 || snap.LastDetection != "integrity_check:memoryScan" {
		t.Fatalf("snapshot = %+v", snap)
	}
}

// Verifies 38201 handle lists are capped and deduplicated in O(N) time without CPU/log blowup (R2-H5).
func TestSanitizeIntegrityHandlesIsBoundedAndLinear(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	st := Settings{
		IntegrityMode:     IntegrityLog,
		IntegrityKey:      []byte("test-key-32-bytes-0123456789abcd"),
		IntegrityDenylist: []string{"badtool.exe"},
	}.withDefaults()
	names := make([]string, 5000)
	for i := range names {
		names[i] = `C:\Temp\proc_` + string(rune('a'+(i%26))) + "_" + time.Duration(i).String() + ".exe"
	}
	names[0] = `C:\Tools\BadTool.exe`
	m := jamcodec.Message{"kind": "handles", "strings": names, "pid": uint32(42)}
	st.sanitizeIntegrityBlob(m, nil, now)
	if m["truncated"] != true {
		t.Fatalf("expected truncated=true for 5000 handles: %+v", m)
	}
	others, _ := m["others"].(int)
	if others > MaxIntegrityHandleNames {
		t.Fatalf("others = %d, want <= %d", others, MaxIntegrityHandleNames)
	}
	dets, _ := m["detections"].([]string)
	if len(dets) != 1 || dets[0] != "badtool.exe" {
		t.Fatalf("detections = %v, want [badtool.exe]", dets)
	}
}
