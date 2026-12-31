// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"openwatch/internal/logx"
	"openwatch/internal/netowner"
	"openwatch/internal/telemetry"
)

func TestATelemetryPortThatIsAnotherTCPPortIsRefused(t *testing.T) {
	cfg := DefaultConfig()
	cfg.IngestPort = cfg.SignOnPort
	if checkPorts(cfg) == nil {
		t.Fatal("the telemetry and password sign-in ports were both taken")
	}
}

// envelopeOf builds a serialized telemetry envelope: context, package name, event name, and payload.
func envelopeOf(group, name, payload string) []byte {
	var out []byte
	for i, value := range []string{"ctx", group, name, payload} {
		out = binary.AppendUvarint(out, uint64(i+1)<<3|2)
		out = binary.AppendUvarint(out, uint64(len(value)))
		out = append(out, value...)
	}
	return out
}

// Catches: telemetry from a local game stored without its account, or non-game senders accepted.
// Tests both single-event octet-stream posts and multipart/mixed batches.
func TestTheGamesTelemetryIsKeptWithItsAccount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	reports, err := telemetry.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	games := newLocalGames(`C:\game\client.exe`, "Alpha")
	var image atomic.Value
	image.Store(`C:\game\client.exe`)
	games.peerOf = func(net.Conn) (netowner.Process, error) {
		return netowner.Process{PID: 7, Image: image.Load().(string)}, nil
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done, err := startIngest(ctx, l, "", "", games, reports, logx.New(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	url := fmt.Sprintf("http://%s/-----/data", l.Addr())
	post := func(contentType string, body []byte) (int, error) {
		r, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
		r.Header.Set("User-Agent", "telemetry-sdk-cpp/1")
		r.Header.Set("Content-Type", contentType)
		r.Header.Set("Cache-Control", "no-cache")
		r.Header.Set("Pragma", "no-cache")
		r.Close = true
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			return 0, err
		}
		resp.Body.Close()
		return resp.StatusCode, nil
	}

	if code, err := post("application/octet-stream", envelopeOf("Pro.Client.Engine", "GameData", "one")); err != nil || code != http.StatusOK {
		t.Fatalf("one event: %d, %v", code, err)
	}
	var batch bytes.Buffer
	for _, e := range [][]byte{envelopeOf("Pro.Client.UX", "UXScreenStatus", "two"), envelopeOf("Pro.Client.UX", "UXWatchMovie", "three")} {
		fmt.Fprintf(&batch, "\r\n--telem-boundary\r\nContent-Type: application/octet-stream\r\nContent-Length: %d\r\n\r\n", len(e))
		batch.Write(e)
	}
	batch.WriteString("\r\n--telem-boundary--\r\n")
	if code, err := post(`multipart/mixed; boundary="telem-boundary"`, batch.Bytes()); err != nil || code != http.StatusOK {
		t.Fatalf("a batch: %d, %v", code, err)
	}
	image.Store(`C:\other\program.exe`)
	if _, err := post("application/octet-stream", envelopeOf("P", "N", "x")); err == nil {
		t.Error("a program that is not the game was answered")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	reports.Close()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 {
		t.Fatalf("%d lines, want 3: %s", len(lines), raw)
	}
	for i, group := range []string{"Pro.Client.Engine/GameData", "Pro.Client.UX/UXScreenStatus", "Pro.Client.UX/UXWatchMovie"} {
		for _, want := range []string{`"source":"ingest"`, `"account":"Alpha"`, `"group":"` + group + `"`} {
			if !strings.Contains(lines[i], want) {
				t.Errorf("line %d %q lacks %s", i, lines[i], want)
			}
		}
		if strings.Contains(lines[i], `"from"`) {
			t.Errorf("line %d %q keeps the address of a known game", i, lines[i])
		}
	}
}
