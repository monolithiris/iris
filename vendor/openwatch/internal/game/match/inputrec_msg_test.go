// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/logx"
)

// A message written on a "msg" line reads back with its types (recordMessage): a GUID above 2^53 exact, the bytes as bytes,
// a float as a float, the nested entity reference as a message, so the replay hands GameMessage what the live match had.
func TestARecordedMessageReadsBackWithItsTypes(t *testing.T) {
	t.Parallel()
	in := jamcodec.Message{
		"+0xA8": uint64(guidname.MessagePickHero), "+0x80": []byte{1, 2, 0xFF}, "+0x78": jamcodec.Message{"+0x0": uint32(0x40000123)},
		"+0x90": float32(1.25), "+0x98": 2.5, "+0xB0": true, "+0xB8": []any{uint64(7), "x"},
	}
	out, err := decodeRecorded(encodeRecorded(in))
	if err != nil {
		t.Fatal(err)
	}
	if got := jamcodec.UintAt(out, "+0xA8"); got != guidname.MessagePickHero {
		t.Errorf("+0xA8 = %#x", got)
	}
	if got := jamcodec.BytesAt(out, "+0x80"); !bytes.Equal(got, []byte{1, 2, 0xFF}) {
		t.Errorf("+0x80 = %v", got)
	}
	if got := jamcodec.UintAt(jamcodec.MessageAt(out, "+0x78"), "+0x0"); got != 0x40000123 {
		t.Errorf("+0x78 = %#x", got)
	}
	if got, ok := out["+0x90"].(float32); !ok || got != 1.25 {
		t.Errorf("+0x90 = %#v", out["+0x90"])
	}
	if got, ok := out["+0x98"].(float64); !ok || got != 2.5 {
		t.Errorf("+0x98 = %#v", out["+0x98"])
	}
	if !jamcodec.BoolAt(out, "+0xB0") {
		t.Errorf("+0xB0 = %#v", out["+0xB0"])
	}
	if list := jamcodec.ListAt(out, "+0xB8"); len(list) != 2 || list[1] != "x" {
		t.Errorf("+0xB8 = %#v", out["+0xB8"])
	} else if n, ok := jamcodec.Uint(list[0]); !ok || n != 7 {
		t.Errorf("+0xB8[0] = %#v", list[0])
	}
}

// TestAMessageBesideTheCommandsIsRecorded: a setting change (as a wheel choice, a game message, the hero options) writes a
// "msg" line with its kind, the match tick, the sender's entity and the message, which reads back whole.
func TestAMessageBesideTheCommandsIsRecorded(t *testing.T) {
	t.Setenv("OW174_INPUT_RECORD", "on")
	dir := t.TempDir()
	m := &Match{deps: &Deps{InputsDir: dir, Log: logx.New(io.Discard)}}
	m.id[0], m.id[1] = 1, 2
	m.tick = 40
	p := &Player{m: m, name: "probe", entity: 0x123}
	m.ChangeSetting(p, jamcodec.Message{"+0x78": uint64(1), "+0x80": uint32(0x2A)})
	m.ChangeSetting(&Player{m: m, name: "bot", bot: &heroBot{}}, jamcodec.Message{"+0x78": uint64(1), "+0x80": uint32(0x2A)})
	m.inputs.close()
	raw, err := os.ReadFile(filepath.Join(dir, "00000000000000010000000000000002-inputs.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var lines []map[string]any
	for _, l := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		var v map[string]any
		if err := json.Unmarshal(l, &v); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, v)
	}
	if len(lines) != 2 || lines[1]["t"] != "msg" || lines[1]["kind"] != recordedSetting || lines[1]["k"] != 40.0 || lines[1]["e"] != float64(0x123) {
		t.Fatalf("lines %v", lines)
	}
	v, err := decodeRecorded(lines[1]["v"].(string))
	if err != nil || jamcodec.UintAt(v, "+0x80") != 0x2A || jamcodec.UintAt(v, "+0x78") != 1 {
		t.Fatalf("v %v %v", v, err)
	}
}

// A spectator's camera save (21620) and its spectate options (42700) write "msg" lines of their own kinds, so a replay hands
// them to SaveCamera and SpectateOptions between the same ticks.
func TestASpectatorsCameraMessagesAreRecorded(t *testing.T) {
	t.Setenv("OW174_INPUT_RECORD", "on")
	dir := t.TempDir()
	m := &Match{deps: &Deps{InputsDir: dir, Log: logx.New(io.Discard)}}
	m.id[0], m.id[1] = 1, 2
	p := &Player{m: m, name: "watcher", entity: 0x124, team: gamehost.SpectatorTeam}
	m.SaveCamera(p, jamcodec.Message{"+0x78": uint64(2), "+0x7c": 60.0})
	m.SpectateOptions(p, jamcodec.Message{"+0x78": uint64(1), "+0x7c": uint64(0)})
	m.inputs.close()
	raw, err := os.ReadFile(filepath.Join(dir, "00000000000000010000000000000002-inputs.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var kinds []any
	for _, l := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		var v map[string]any
		if err := json.Unmarshal(l, &v); err != nil {
			t.Fatal(err)
		}
		if v["t"] == "msg" {
			kinds = append(kinds, v["kind"])
		}
	}
	if len(kinds) != 2 || kinds[0] != recordedCamera || kinds[1] != recordedSpectate {
		t.Fatalf("msg kinds %v, want [%s %s]", kinds, recordedCamera, recordedSpectate)
	}
	if p.spectateOptions != 1 {
		t.Fatalf("the options after the toggle are %#x, want 0x1", p.spectateOptions)
	}
}
