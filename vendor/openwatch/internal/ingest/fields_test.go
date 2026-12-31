// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package ingest_test

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"openwatch/internal/ingest"
	"openwatch/internal/telemetry"
)

func pbFieldBytes(num uint64, b []byte) []byte {
	out := binary.AppendUvarint(nil, num<<3|2)
	out = binary.AppendUvarint(out, uint64(len(b)))
	return append(out, b...)
}

func pbFieldString(num uint64, s string) []byte {
	return pbFieldBytes(num, []byte(s))
}

func pbFieldVarint(num uint64, v uint64) []byte {
	out := binary.AppendUvarint(nil, num<<3)
	return binary.AppendUvarint(out, v)
}

func pbFieldFloat32(num uint64, v float32) []byte {
	out := binary.AppendUvarint(nil, num<<3|5)
	return binary.LittleEndian.AppendUint32(out, math.Float32bits(v))
}

func pbFieldFloat64(num uint64, v float64) []byte {
	out := binary.AppendUvarint(nil, num<<3|1)
	return binary.LittleEndian.AppendUint64(out, math.Float64bits(v))
}

// Catches: regression in schema-aware decoding of Context, FlowInfo, and known Blizzard.Telemetry payloads.
func TestTelemetrySchemasDecodeWithNamesAndFallbacks(t *testing.T) {
	t.Parallel()

	ctxMsg := append(
		pbFieldBytes(1, append(
			pbFieldString(1, "Pro"),
			pbFieldBytes(100, pbFieldString(1, "TelemSdk"))...,
		)),
		append(
			pbFieldVarint(2, 123456),
			pbFieldBytes(4, append(
				pbFieldString(3, "client"),
				append(pbFieldString(100, "tagA"), pbFieldString(100, "tagB")...)...,
			))...,
		)...,
	)
	flowMsg := append(pbFieldVarint(1, 0), pbFieldFloat32(2, 0.5)...)
	statsOpts := append(
		pbFieldString(1, "http://127.0.0.1:13727/data"),
		append(pbFieldVarint(4, 1), pbFieldVarint(6, 0)...)...,
	)
	statsMsg := append(
		pbFieldVarint(1, 9001),
		append(
			pbFieldFloat64(40, 3.5),
			append(
				pbFieldVarint(41, 12), // unverified field number stays decimal
				pbFieldBytes(60, statsOpts)...,
			)...,
		)...,
	)

	var env []byte
	env = append(env, pbFieldBytes(1, ctxMsg)...)
	env = append(env, pbFieldString(2, "Blizzard.Telemetry.Telem.Sdk")...)
	env = append(env, pbFieldString(3, "Statistics")...)
	env = append(env, pbFieldBytes(4, statsMsg)...)
	env = append(env, pbFieldBytes(10, flowMsg)...)

	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	log, err := telemetry.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/data", bytes.NewReader(env))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set("Content-Type", "application/octet-stream")
	(&ingest.Handler{Log: log}).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		log.Close()
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	log.Close()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var line struct {
		Group string       `json:"group"`
		Value ingest.Event `json:"value"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(raw))), &line); err != nil {
		t.Fatalf("json %q: %v", raw, err)
	}
	if line.Group != "Blizzard.Telemetry.Telem.Sdk/Statistics" {
		t.Fatalf("group = %q", line.Group)
	}
	if got := line.Value.FlowFields["rule_type"]; got != "SAMPLING" {
		t.Fatalf("flow rule_type = %#v, want SAMPLING", got)
	}
	if got := line.Value.FlowFields["rate"]; got != 0.5 {
		t.Fatalf("flow rate = %#v, want 0.5", got)
	}
	prog := line.Value.ContextFields["program"].(map[string]any)
	if prog["id"] != "Pro" || prog["sdk"].(map[string]any)["name"] != "TelemSdk" {
		t.Fatalf("context program = %#v", prog)
	}
	host := line.Value.ContextFields["host"].(map[string]any)
	if host["type"] != "client" || !reflect.DeepEqual(host["tags"], []any{"tagA", "tagB"}) {
		t.Fatalf("context host = %#v", host)
	}
	pf := line.Value.PayloadFields
	if pf["uptime_ms"] != float64(9001) || pf["avg_batch_size"] != 3.5 || pf["41"] != float64(12) {
		t.Fatalf("payload fields = %#v", pf)
	}
	opts := pf["opts"].(map[string]any)
	if opts["ingest_url"] != "http://127.0.0.1:13727/data" || opts["batching_enabled"] != true || opts["metrics_thread_enabled"] != false {
		t.Fatalf("opts = %#v", opts)
	}
}

// Catches: regressions in VoiceClient unsigned status, Context trace/host order, and typed LITE_RUNTIME Pro/Network schemas.
func TestTelemetrySchemasTypedProAndNetworkPayloads(t *testing.T) {
	t.Parallel()

	postEvent := func(pkg, name string, payload []byte, ctx []byte) ingest.Event {
		var env []byte
		if len(ctx) > 0 {
			env = append(env, pbFieldBytes(1, ctx)...)
		}
		env = append(env, pbFieldString(2, pkg)...)
		env = append(env, pbFieldString(3, name)...)
		env = append(env, pbFieldBytes(4, payload)...)

		path := filepath.Join(t.TempDir(), "telemetry.jsonl")
		log, err := telemetry.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/data", bytes.NewReader(env))
		req.Header.Set("Content-Type", "application/octet-stream")
		(&ingest.Handler{Log: log}).ServeHTTP(rec, req)
		log.Close()
		if rec.Code != http.StatusOK {
			t.Fatalf("%s/%s status = %d", pkg, name, rec.Code)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var line struct {
			Value ingest.Event `json:"value"`
		}
		if err := json.Unmarshal([]byte(strings.TrimSpace(string(raw))), &line); err != nil {
			t.Fatalf("%s/%s json %q: %v", pkg, name, raw, err)
		}
		return line.Value
	}

	leaveEv := postEvent(
		"Blizzard.Telemetry.VoiceClient", "ChannelLeave",
		append(pbFieldString(1, "chan"), pbFieldVarint(3, 0x80000001)...),
		pbFieldBytes(5, pbFieldString(1, "trace-1")),
	)
	if got := leaveEv.PayloadFields["status"]; got != float64(0x80000001) {
		t.Fatalf("ChannelLeave.status = %#v, want uint32 %d", got, uint32(0x80000001))
	}
	if tr := leaveEv.ContextFields["trace"].(map[string]any); tr["1"] != "trace-1" {
		t.Fatalf("context trace = %#v", tr)
	}

	tcpEv := postEvent(
		"Blizzard.Telemetry.Standard.Network", "TcpQualitySample",
		append(pbFieldFloat32(100, 1.5), pbFieldBytes(111, pbFieldFloat32(2, 0.25))...),
		nil,
	)
	if tcpEv.PayloadFields["100"] != 1.5 || tcpEv.PayloadFields["111"].(map[string]any)["2"] != 0.25 {
		t.Fatalf("TcpQualitySample = %#v", tcpEv.PayloadFields)
	}

	perfPayload := append(
		pbFieldBytes(1, pbFieldBytes(1, pbFieldVarint(1, 7))),
		append(
			pbFieldBytes(3, pbFieldVarint(9, ^uint64(4))),
			append(
				pbFieldBytes(4, nil),
				pbFieldBytes(10, pbFieldFloat32(1, 16.5))...,
			)...,
		)...,
	)
	perfEv := postEvent("Blizzard.Telemetry.Pro.Client.Engine", "GamePerformance", perfPayload, nil)
	if perfEv.PayloadFields["3"].(map[string]any)["9"] != float64(-5) {
		t.Fatalf("GamePerformance.MachineData = %#v", perfEv.PayloadFields["3"])
	}
	if got := perfEv.PayloadFields["4"].(map[string]any); len(got) != 0 {
		t.Fatalf("GamePerformance.GameData empty = %#v", got)
	}
	if perfEv.PayloadFields["10"].(map[string]any)["1"] != 16.5 {
		t.Fatalf("GamePerformance.HistogramData = %#v", perfEv.PayloadFields["10"])
	}

	logonEv := postEvent(
		"Blizzard.Telemetry.Pro.Client.Authentication", "LogonDuration",
		append(pbFieldVarint(1, 500), pbFieldVarint(2, 1)...),
		nil,
	)
	if logonEv.PayloadFields["1"] != float64(500) || logonEv.PayloadFields["2"] != true {
		t.Fatalf("LogonDuration = %#v", logonEv.PayloadFields)
	}

	replayEv := postEvent(
		"Blizzard.Telemetry.Pro.Client.Replay", "MatchHistoryMatchComment",
		append(pbFieldVarint(1, ^uint64(0)), pbFieldBytes(7, pbFieldVarint(10, 1))...),
		nil,
	)
	if replayEv.PayloadFields["1"] != float64(-1) || replayEv.PayloadFields["7"].(map[string]any)["10"] != true {
		t.Fatalf("MatchHistoryMatchComment = %#v", replayEv.PayloadFields)
	}

	uxEv := postEvent(
		"Blizzard.Telemetry.Pro.Client.UX", "UXScreenStatus",
		append(pbFieldVarint(3, ^uint64(1)), pbFieldBytes(8, nil)...),
		nil,
	)
	if uxEv.PayloadFields["3"] != float64(-2) || len(uxEv.PayloadFields["8"].(map[string]any)) != 0 {
		t.Fatalf("UXScreenStatus = %#v", uxEv.PayloadFields)
	}

	worldEv := postEvent(
		"Blizzard.Telemetry.Pro.Client.World", "MapLoadStalled",
		append(
			pbFieldFloat32(7, 2.5),
			pbFieldBytes(15, pbFieldBytes(4, pbFieldVarint(2, 1)))...,
		),
		nil,
	)
	if worldEv.PayloadFields["7"] != 2.5 {
		t.Fatalf("MapLoadStalled.7 = %#v", worldEv.PayloadFields["7"])
	}
	if got := worldEv.PayloadFields["15"].(map[string]any)["4"].(map[string]any)["2"]; got != true {
		t.Fatalf("MapLoadStalled.15.4.2 = %#v", got)
	}
}
