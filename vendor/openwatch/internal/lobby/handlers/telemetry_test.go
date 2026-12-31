// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/telemetry"
	"openwatch/internal/testutil"
)

// Catches: the lobby dropping standard telemetry reports a client sends.
func TestAClientReportIsKeptWithItsAccount(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	reports, err := telemetry.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reports.Close()
	f.h.Server.Telemetry = reports
	a := f.login("Alpha")
	a.Send(jamgroups.ClientReports, 38200, jamcodec.Message{"+0x78": "status"})
	var kept string
	testutil.WaitFor(t, "the report in the file", func() bool {
		raw, _ := os.ReadFile(path)
		kept = string(raw)
		return strings.HasSuffix(kept, "\n")
	})
	for _, want := range []string{`"source":"lobby"`, `"account":"Alpha"`, `"name":"runCommand"`, `"id":38200`, `"command":"status"`} {
		if !strings.Contains(kept, want) {
			t.Errorf("the line %q lacks %s", kept, want)
		}
	}
}

// Catches: a known report stored with raw wire offsets instead of named fields.
func TestAScreenTimeReportIsKeptWithItsNames(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	reports, err := telemetry.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reports.Close()
	f.h.Server.Telemetry = reports
	a := f.login("Alpha")
	a.Send(jamgroups.ScreenTimeReports, 58400, jamcodec.Message{"+0x78": []any{
		jamcodec.Message{"+0x0": uint64(100), "+0x8": uint64(130), "+0x10": int32(5)},
	}})
	var kept string
	testutil.WaitFor(t, "the report in the file", func() bool {
		raw, _ := os.ReadFile(path)
		kept = string(raw)
		return strings.HasSuffix(kept, "\n")
	})
	for _, want := range []string{`"name":"screenTime"`, `"id":58400`, `"screens":[{`, `"start":100`, `"end":130`, `"screen":5`} {
		if !strings.Contains(kept, want) {
			t.Errorf("the line %q lacks %s", kept, want)
		}
	}
}

// Catches: voice line usage reports stored without named GUID fields.
func TestAVoiceLineReportIsKeptWithItsNames(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	reports, err := telemetry.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reports.Close()
	f.h.Server.Telemetry = reports
	a := f.login("Alpha")
	a.Send(jamgroups.UsageReports, 39200, jamcodec.Message{"+0x78": []any{
		jamcodec.Message{"+0x0": uint64(0x07A000000000001D), "+0x8": uint64(0x076000000000000D), "+0x10": uint32(3)},
	}, "+0x90": int32(1)})
	var kept string
	testutil.WaitFor(t, "the report in the file", func() bool {
		raw, _ := os.ReadFile(path)
		kept = string(raw)
		return strings.HasSuffix(kept, "\n")
	})
	for _, want := range []string{`"name":"voiceLines"`, `"entries":[{`, `"voiceSet":`, `"voiceLine":`, `"+0x10":3`} {
		if !strings.Contains(kept, want) {
			t.Errorf("the line %q lacks %s", kept, want)
		}
	}
}

// Catches: unsolicited 38201/38202/38203 reports persisted to telemetry or captured when integrity is off.
func TestUnsolicitedIntegrityReportsAreIgnored(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	captureDir := t.TempDir()
	f.h.Server.CaptureDir = captureDir
	f.h.Server.Switches = func(name string) string {
		if name == lobby.CaptureSwitch {
			return "on"
		}
		return ""
	}
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	reports, err := telemetry.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	f.h.Server.Telemetry = reports
	a := f.login("Alpha")
	a.Send(jamgroups.ClientReports, 38201, jamcodec.Message{"+0x78": []any{uint64(1), uint64(2), uint64(3), uint64(4)}})
	a.Send(jamgroups.ClientReports, 38202, jamcodec.Message{"+0x78": uint64(4), "+0x7C": uint64(0x94), "+0x80": int64(99)})
	a.Send(jamgroups.ClientReports, 38203, jamcodec.Message{"+0x78": int32(0)})
	// The session reads in order: once a chat command is answered, the reports before it have been handled.
	f.say(a, ".team3")
	reports.Close()
	if raw, _ := os.ReadFile(path); len(raw) != 0 {
		t.Fatalf("unsolicited integrity reports were persisted:\n%s", raw)
	}
	if entries, _ := os.ReadDir(captureDir); len(entries) != 0 {
		t.Fatalf("integrity reports were written to capture dir: %v", entries)
	}
}

// Catches: integrity reports leaking into standard telemetry or stored without session consent.
func TestIntegrityReportsRequireConsentAndStayOutOfTelemetry(t *testing.T) {
	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = mm
		handlers.Register(s, mm)
	}, lobby.Settings{
		IntegrityMode:         lobby.IntegrityLog,
		IntegrityPollInterval: time.Hour,
	})
	dir := t.TempDir()
	telPath := filepath.Join(dir, "telemetry.jsonl")
	intPath := filepath.Join(dir, "integrity.jsonl")
	telLog, err := telemetry.Open(telPath)
	if err != nil {
		t.Fatal(err)
	}
	intLog, err := telemetry.Open(intPath)
	if err != nil {
		t.Fatal(err)
	}
	h.Server.Telemetry = telLog
	h.Server.Integrity = intLog

	// Unconsented session: 38202 and 38203 must be ignored.
	unconsented := h.Login("Bravo")
	unconsented.Expect(jamgroups.InConnect, 20500)
	unconsented.Send(jamgroups.ClientReports, 38202, jamcodec.Message{"+0x78": uint64(4), "+0x7C": uint64(1), "+0x80": int64(2)})
	unconsented.Flush()

	// Consented session: 38202 goes to Integrity log only, never Telemetry.
	h.Server.IntegrityConsent = func(account string, _ uint64) (string, string, bool) {
		if account == "Alpha" {
			return "test-digest", "", true
		}
		return "", "", false
	}
	consented := h.Login("Alpha")
	consented.Expect(jamgroups.InConnect, 20500)
	consented.Send(jamgroups.ClientReports, 38202, jamcodec.Message{"+0x78": uint64(4), "+0x7C": uint64(0x94), "+0x80": int64(99)})
	testutil.WaitFor(t, "consented 38202 written to integrity log", func() bool {
		raw, _ := os.ReadFile(intPath)
		return strings.Contains(string(raw), `"account":"Alpha"`)
	})

	telLog.Close()
	intLog.Close()

	if raw, _ := os.ReadFile(telPath); len(raw) != 0 {
		t.Fatalf("integrity report leaked into telemetry.jsonl:\n%s", raw)
	}
	intRaw, _ := os.ReadFile(intPath)
	if strings.Contains(string(intRaw), `"Bravo"`) {
		t.Fatalf("unconsented report stored in integrity log:\n%s", intRaw)
	}
	if !strings.Contains(string(intRaw), `"checkKind":"memoryScan"`) {
		t.Fatalf("consented report missing neutral checkKind:\n%s", intRaw)
	}
}
