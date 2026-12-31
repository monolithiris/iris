// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package telemetry

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"openwatch/internal/fileutil"
)

// Catches: integrity reports kept past their days or their bytes, or readable by other users of the machine.
func TestKeptFilesAreBoundedByAgeAndSize(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	for _, day := range []string{"2026-10-01", "2026-10-29", "2026-11-27"} {
		if err := os.WriteFile(filepath.Join(dir, "integrity-"+day+".jsonl"), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	keep := filepath.Join(dir, "other.jsonl")
	if err := os.WriteFile(keep, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	clock := now
	l, err := OpenKept(dir, "integrity", Kept{MaxAge: 30 * 24 * time.Hour, MaxBytes: 4096}, func() time.Time { return clock })
	if err != nil {
		t.Fatal(err)
	}
	l.Add(Report{Source: "lobby", Account: "Alpha", ID: 38202, Value: 1})
	l.Close()

	names := func() []string {
		m, _ := filepath.Glob(filepath.Join(dir, "integrity-*.jsonl"))
		for i := range m {
			m[i] = filepath.Base(m[i])
		}
		return m
	}
	if got := strings.Join(names(), " "); got != "integrity-2026-10-29.jsonl integrity-2026-11-27.jsonl integrity-2026-11-28.jsonl" {
		t.Fatalf("files after open = %s", got)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatal("a file of another name was removed")
	}
	info, err := os.Stat(filepath.Join(dir, "integrity-2026-11-28.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 0600", info.Mode().Perm())
	}
	if private, err := fileutil.IsPrivate(dir); err != nil || !private {
		t.Fatalf("dir IsPrivate = %v, %v, want true, nil", private, err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "integrity-2026-11-28.jsonl"))
	if !strings.Contains(string(raw), `"account":"Alpha"`) {
		t.Fatalf("the day's file = %q", raw)
	}

	// Past MaxBytes the oldest days go first.
	l, err = OpenKept(dir, "integrity", Kept{MaxAge: 30 * 24 * time.Hour, MaxBytes: 300}, func() time.Time { return clock })
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		l.Add(Report{Source: "lobby", Account: "Alpha", ID: 38202, Value: strings.Repeat("v", 40)})
	}
	l.Close()
	var total int64
	for _, n := range names() {
		info, _ := os.Stat(filepath.Join(dir, n))
		total += info.Size()
	}
	if total > 300+300/16+200 {
		t.Fatalf("files take %d bytes, over the bound", total)
	}
	if strings.Contains(strings.Join(names(), " "), "2026-10-29") {
		t.Fatalf("the oldest day was kept over the bound: %v", names())
	}

	// A new day while the log runs gets its own file, and the day before keeps its lines.
	clock = now.Add(24 * time.Hour)
	l, err = OpenKept(dir, "integrity", Kept{MaxAge: 30 * 24 * time.Hour}, func() time.Time { return clock })
	if err != nil {
		t.Fatal(err)
	}
	l.Add(Report{Source: "lobby", Account: "Day29", ID: 38202, Value: 1})
	time.Sleep(50 * time.Millisecond) // the line reaches the file before the clock moves
	clock = now.Add(48 * time.Hour)
	l.Add(Report{Source: "lobby", Account: "Day30", ID: 38202, Value: 1})
	l.Close()
	for day, account := range map[string]string{"2026-11-29": "Day29", "2026-11-30": "Day30"} {
		raw, _ := os.ReadFile(filepath.Join(dir, "integrity-"+day+".jsonl"))
		if !strings.Contains(string(raw), account) || strings.Count(string(raw), "\n") != 1 {
			t.Fatalf("%s = %q", day, raw)
		}
	}
}

// Catches: a flood of one day wiping that day's earlier reports, or a file dated after today (a clock set back) kept.
func TestAFullDayKeepsItsFirstLines(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	if err := os.WriteFile(filepath.Join(dir, "integrity-2026-12-05.jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var told []string
	l, err := OpenKept(dir, "integrity", Kept{MaxAge: 30 * 24 * time.Hour, MaxBytes: 1600, Full: func(day string) { told = append(told, day) }}, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	l.Add(Report{Source: "lobby", Account: "First", ID: 38202, Value: 1})
	for range 200 {
		l.Add(Report{Source: "lobby", Account: "Flood", ID: 38201, Value: strings.Repeat("v", 60)})
	}
	l.Add(Report{Source: "lobby", Account: "Found", ID: 38202, Value: 1, Detection: true})
	l.Close()
	if len(told) != 1 || told[0] != "2026-11-28" {
		t.Fatalf("told of a full day: %v, want once", told)
	}
	if _, err := os.Stat(filepath.Join(dir, "integrity-2026-12-05.jsonl")); err == nil {
		t.Fatal("a file dated after today was kept")
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "integrity-2026-11-28.jsonl"))
	if !strings.Contains(string(raw), `"account":"First"`) {
		t.Fatal("the day's first report is gone")
	}
	if !strings.Contains(string(raw), `"account":"Found"`) {
		t.Fatal("a detection after the day was full was dropped")
	}
	if len(raw) > 1600+1600/4+200 {
		t.Fatalf("the day takes %d bytes, over the bound", len(raw))
	}
}
