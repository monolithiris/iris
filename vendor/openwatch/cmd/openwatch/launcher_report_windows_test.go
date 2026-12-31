// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owclient

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoginReportStages(t *testing.T) {
	for _, tc := range []struct {
		name  string
		steps []joinStep
		want  string
	}{
		{"launch failure", []joinStep{startingGame}, "did not start"},
		{"no dial", []joinStep{gameStarted}, "received no connection"},
		{"only local", []joinStep{gameStarted, localDial, localClosed}, "no game channel was requested"},
		{"server unavailable", []joinStep{gameStarted, localDial, channelRequested, channelFailed}, "none opened"},
		{"retry", []joinStep{gameStarted, localDial, channelRequested, channelFailed, channelRequested, channelOpened, channelClosed}, "A game channel opened."},
		{"early connection", []joinStep{localDial, channelRequested, channelOpened, gameStarted}, "A game channel opened."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var report string
			r := newLoginReport(false, false, func(_, text string) { report = text })
			for _, step := range tc.steps {
				r.note(step, 0)
			}
			r.waiting()
			if strings.Contains(report, "Still waiting") != (r.started && !r.opened) {
				t.Fatal(report)
			}
			if r.started {
				r.note(gameExited, 42)
			}
			base := t.TempDir()
			result := r.finish(base, "")
			if !strings.Contains(result, tc.want) || r.started && !strings.Contains(result, "code 42") {
				t.Fatalf("wrong result: %s", result)
			}
			saved, err := os.ReadFile(filepath.Join(base, reportName))
			if err != nil || string(saved) != report {
				t.Fatal("saved report does not match Copy report", err)
			}
			r.waiting()
			r.note(localDial, 0)
			if string(saved) != report {
				t.Fatal("late callback changed a finished report")
			}
		})
	}
}

func TestLoginReportOnlySharesCounters(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "client-private.log")
	line := "relay streams 0 of 0 swapped, sends 0, receives 0, bytes out 0 in 0, pipe errors 0, closes by the server 0, scans 461 after 1 dials"
	raw := strings.Repeat("secret ", 11000) + "\nrelay: scan 1 read 0 MB in 0 regions in 12 ms\nrelay: scan 2 read 12 MB in 9 regions in 12 ms\n" + line + "\n192.0.2.1 PRIVATE_ACCOUNT secret --custom-flag " + base
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	var report string
	r := newLoginReport(true, false, func(_, text string) { report = text })
	r.note(gameStarted, 0)
	r.note(routeNoReply, 0)
	r.note(routeDirect, 0)
	r.note(localDial, 0)
	r.note(localClosed, 0)
	r.note(gameExited, 0)
	r.finish(base, path)
	for _, key := range []string{"No reply to the UDP route check", "Local connection closed", "1/2", "461 checks", "0/0 streams", "no game channel was requested", "Custom arguments: true"} {
		if !strings.Contains(report, key) {
			t.Fatalf("missing %q in %s", key, report)
		}
	}
	for _, key := range []string{"secret", "PRIVATE_ACCOUNT", "192.0.2.1", "--custom-flag", base, "client-private"} {
		if strings.Contains(report, key) {
			t.Error("unexpected private text")
		}
	}
}
