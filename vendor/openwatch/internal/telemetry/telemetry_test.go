// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package telemetry

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestALogKeepsEachReportAsOneLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	l.Add(Report{Time: at, Source: "lobby", Account: "Alpha", ID: 38203, Value: map[string]any{"+0x78": int32(7)}})
	l.Add(Report{Time: at, Source: "game", Account: "Beta", Group: "ClientOutStats", ID: 25701, Value: nil})
	l.Close()
	l.Add(Report{Source: "lobby"}) // after Close: dropped, no panic

	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var got []Report
	for lines := bufio.NewScanner(file); lines.Scan(); {
		var r Report
		if err := json.Unmarshal(lines.Bytes(), &r); err != nil {
			t.Fatalf("line %q: %v", lines.Text(), err)
		}
		got = append(got, r)
	}
	if len(got) != 2 {
		t.Fatalf("%d lines, want 2", len(got))
	}
	if r := got[0]; r.Source != "lobby" || r.Account != "Alpha" || r.ID != 38203 || !r.Time.Equal(at) {
		t.Errorf("first line: %+v", r)
	}
	if r := got[1]; r.Group != "ClientOutStats" || r.ID != 25701 {
		t.Errorf("second line: %+v", r)
	}
}

func TestANilLogKeepsNothing(t *testing.T) {
	var l *Log
	l.Add(Report{Source: "lobby"})
	l.Close()
	if l.Dropped() != 0 {
		t.Error("a nil Log counted a drop")
	}
}

func TestAReportThatIsNotJSONIsDropped(t *testing.T) {
	l, err := Open(filepath.Join(t.TempDir(), "telemetry.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.Add(Report{Source: "game", Value: make(chan int)})
	if l.Dropped() != 1 {
		t.Errorf("dropped %d, want 1", l.Dropped())
	}
}
