// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package ingest

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openwatch/internal/telemetry"
)

func field(number int, value string) []byte {
	out := binary.AppendUvarint(nil, uint64(number)<<3|2)
	out = binary.AppendUvarint(out, uint64(len(value)))
	return append(out, value...)
}

func event(group, name, payload string) []byte {
	return bytes.Join([][]byte{field(1, "ctx"), field(2, group), field(3, name), field(4, payload)}, nil)
}

// Catches: the client's telemetry posts answered with something other than a 2xx, or their events not kept one a line.
func TestTheEventsTheClientPostsAreKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	reports, err := telemetry.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	h := Handler{Log: reports}
	post := func(contentType string, body []byte) int {
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:13727/-----/data", bytes.NewReader(body))
		r.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if code := post("application/octet-stream", event("Blizzard.Telemetry.Pro.Client.Engine", "GameData", "one")); code != http.StatusOK {
		t.Errorf("a single event: status %d", code)
	}
	var multi bytes.Buffer
	for _, e := range [][]byte{event("P", "A", "two"), event("P", "B", "three")} {
		multi.WriteString("\r\n--telem-boundary\r\nContent-Type: application/octet-stream\r\n\r\n")
		multi.Write(e)
	}
	multi.WriteString("\r\n--telem-boundary--\r\n")
	if code := post(`multipart/mixed; boundary="telem-boundary"`, multi.Bytes()); code != http.StatusOK {
		t.Errorf("a batch: status %d", code)
	}
	if code := post("application/octet-stream", []byte{0x08, 0x01}); code != http.StatusOK {
		t.Errorf("a body that is no envelope: status %d", code)
	}
	reports.Close()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 4 {
		t.Fatalf("%d lines, want 4: %s", len(lines), raw)
	}
	for i, want := range []string{`"group":"Blizzard.Telemetry.Pro.Client.Engine/GameData"`, `"group":"P/A"`, `"group":"P/B"`, `"raw":"CAE="`} {
		if !strings.Contains(lines[i], want) || !strings.Contains(lines[i], `"source":"ingest"`) {
			t.Errorf("line %d %q lacks %s", i, lines[i], want)
		}
	}
	if !strings.Contains(lines[0], `"payload":"b25l"`) {
		t.Errorf("the first line %q lacks its payload", lines[0])
	}
}

// Catches: an event's message kept only as bytes, or read wrongly when it nests (the shapes of two kinds the client sent:
// LogonDuration, two varints; ClientSettings, a repeated message of two strings).
func TestAnEventDecodesByFieldNumber(t *testing.T) {
	varint := func(number int, v uint64) []byte {
		return binary.AppendUvarint(binary.AppendUvarint(nil, uint64(number)<<3), v)
	}
	logon := bytes.Join([][]byte{varint(1, 1500), varint(2, 1)}, nil)
	setting := func(name, value string) []byte { return field(1, string(append(field(1, name), field(2, value)...))) }
	settings := bytes.Join([][]byte{setting("Volume", "1"), setting("Window", "full")}, nil)
	for _, c := range []struct {
		payload []byte
		want    string
	}{
		{logon, `{"1":1500,"2":1}`},
		{settings, `{"1":[{"1":"Volume","2":"1"},{"1":"Window","2":"full"}]}`},
	} {
		_, e := envelope(bytes.Join([][]byte{field(2, "P"), field(3, "N"), field(4, string(c.payload))}, nil))
		got, err := json.Marshal(e.PayloadFields)
		if err != nil || string(got) != c.want {
			t.Errorf("decoded %s, want %s (%v)", got, c.want, err)
		}
	}
}

// Catches: /flowrules failing to return an empty rule set, which would hold back client telemetry events.
func TestTheFlowRulesAreAnEmptyRuleSet(t *testing.T) {
	w := httptest.NewRecorder()
	(&Handler{}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:13727/-----/data:443/flowrules/Pro/client", nil))
	if w.Code != http.StatusOK || w.Body.Len() != 0 {
		t.Errorf("status %d, body %q", w.Code, w.Body.String())
	}
}

// Catches: telemetry ingest persisting SystemSpecifications, HostInfo, or sender IPs in default discard mode.
func TestEventsAreDiscardedByDefaultWithoutSavingToDisk(t *testing.T) {
	// Zero-value Handler (Log == nil) accepts telemetry with 200 OK and discards everything.
	zero := Handler{}
	for _, tc := range []struct {
		pkg, name, payload string
	}{
		{"Blizzard.Telemetry.Standard", "SystemSpecifications", "cpu-ram-gpu"},
		{"Blizzard.Telemetry.Standard", "HostInfo", "hostname-ip"},
	} {
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:13727/-----/data", bytes.NewReader(event(tc.pkg, tc.name, tc.payload)))
		r.RemoteAddr = "198.51.100.42:54321"
		r.Header.Set("Content-Type", "application/octet-stream")
		w := httptest.NewRecorder()
		zero.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("zero handler %s/%s status = %d, want 200", tc.pkg, tc.name, w.Code)
		}
	}

	// Explicit Discard: true drops events even when a Log is attached.
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	reports, err := telemetry.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	h := Handler{Log: reports, Discard: true}
	post := func(contentType string, body []byte) int {
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:13727/-----/data", bytes.NewReader(body))
		r.RemoteAddr = "198.51.100.42:54321"
		r.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}

	if code := post("application/octet-stream", event("Blizzard.Telemetry.Standard", "SystemSpecifications", "cpu-ram-gpu")); code != http.StatusOK {
		t.Fatalf("SystemSpecifications status = %d, want 200", code)
	}
	if code := post("application/octet-stream", event("Blizzard.Telemetry.Standard", "HostInfo", "hostname-ip")); code != http.StatusOK {
		t.Fatalf("HostInfo status = %d, want 200", code)
	}
	// Oversized payloads are still rejected cleanly in discard mode.
	if code := post("application/octet-stream", bytes.Repeat([]byte("a"), maxBody+1)); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status = %d, want 413", code)
	}

	reports.Close()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(bytes.TrimSpace(raw)) != 0 {
		t.Fatalf("discard mode wrote telemetry to disk: %s", raw)
	}
}

func TestSeenPathsAreBoundedAndQuotedInLogs(t *testing.T) {
	var lines []string
	h := Handler{
		Logf: func(format string, args ...any) {
			lines = append(lines, fmt.Sprintf(format, args...))
		},
	}
	// Path containing a newline must be quoted rather than injecting a forged log line.
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:13727/safe", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.URL.Path = "/bad\n[ingest] forged"
	h.ServeHTTP(httptest.NewRecorder(), req)
	if len(lines) != 1 {
		t.Fatalf("logged %d lines, want 1", len(lines))
	}
	if strings.Contains(lines[0], "\n") || !strings.Contains(lines[0], `"/bad\n[ingest] forged"`) {
		t.Fatalf("log line was not safely quoted: %q", lines[0])
	}

	// Flooding random paths must cap seen at maxSeenPaths.
	for i := 0; i < maxSeenPaths+500; i++ {
		r := httptest.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:13727/rand/%d", i), nil)
		r.RemoteAddr = "127.0.0.1:1234"
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	h.seenMu.Lock()
	gotSeen := len(h.seen)
	h.seenMu.Unlock()
	if gotSeen != maxSeenPaths {
		t.Fatalf("seen map grew to %d entries, want %d", gotSeen, maxSeenPaths)
	}
	if len(lines) != maxSeenPaths {
		t.Fatalf("logged %d lines, want %d", len(lines), maxSeenPaths)
	}
}

func TestNonLoopbackIngestIsRateLimited(t *testing.T) {
	h := Handler{}
	got429 := 0
	for i := 0; i < int(remoteRateBurst)+10; i++ {
		r := httptest.NewRequest(http.MethodPost, "http://198.51.100.1:13727/-----/data", bytes.NewReader([]byte("x")))
		r.RemoteAddr = "198.51.100.77:54321"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code == http.StatusTooManyRequests {
			got429++
		}
	}
	if got429 == 0 {
		t.Fatal("non-loopback ingest flood was not rate limited with 429")
	}
}
