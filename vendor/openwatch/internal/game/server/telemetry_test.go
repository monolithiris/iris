// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openwatch/internal/jamcodec"
	"openwatch/internal/telemetry"
)

// Catches: a game's message that no handler takes leaving only its id in the log.
func TestAMessageNoHandlerTakesIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	reports, err := telemetry.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	log := &linesLog{}
	s := &Server{cfg: Config{Log: log, Telemetry: reports}}
	c := &Client{server: s, addr: &net.UDPAddr{}, player: namedPlayer{}}
	c.message(25701, jamcodec.Message{"+0x78": uint64(5)}, time.Unix(1000, 0))
	c.message(30700, jamcodec.Message{}, time.Unix(1000, 0))
	c.message(42800, jamcodec.Message{}, time.Unix(1000, 0))
	reports.Close()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 {
		t.Fatalf("%d lines, want 3: %s", len(lines), raw)
	}
	for _, want := range []string{`"source":"game"`, `"account":"P"`, `"group":"ClientOutStats"`, `"id":25701`, `"+0x78":5`} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("the line %q lacks %s", lines[0], want)
		}
	}
	if !strings.Contains(lines[1], `"group":"ClientOutCheats"`) {
		t.Errorf("the line %q lacks its group", lines[1])
	}
	if text := strings.Join(log.lines, "\n"); !strings.Contains(text, "30700 of ClientOutCheats (x1)") ||
		!strings.Contains(text, "42800 of 741EC7B2 (x1)") {
		t.Errorf("the log does not name the messages no client code builds:\n%s", text)
	}
}
