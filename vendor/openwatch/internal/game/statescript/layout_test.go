// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript_test

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stu/stuname"
)

// The classes written by their codec layout: what the encoder writes for each, read back by the client's table.

// writer is an encoder that writes every class it can, the withheld ones too.
func writer(t *testing.T) *statescript.Encoder {
	t.Helper()
	e := encoder(t)
	all := &statescript.Encoder{Codecs: e.Codecs}
	e.FamilyOf = all.Writable
	return e
}

// vector is one of the payload vectors in testdata: made by Gamayun's encoder, not recorded from the client.
type vector struct {
	Class     string          `json:"class"`
	Payload   json.RawMessage `json:"payload"`
	FrameTime int             `json:"frame_time"`
	FrameMS   int             `json:"frame_ms"`
	Full      bool            `json:"full"`
	Bytes     string          `json:"bytes"`
	Bits      int             `json:"bits"`
}

// fromJSON is a vector's payload as the encoder takes it: whole numbers as int (uint64 above), lists of objects as
// field lists.
func fromJSON(t *testing.T, raw json.RawMessage) statescript.Payload {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v map[string]any
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	return convert(t, v).(map[string]any)
}

func convert(t *testing.T, v any) any {
	switch x := v.(type) {
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return int(n)
		}
		if u, err := strconv.ParseUint(string(x), 10, 64); err == nil {
			return u
		}
		fl, err := x.Float64()
		if err != nil {
			t.Fatal(err)
		}
		return fl
	case map[string]any:
		out := map[string]any{}
		for k, item := range x {
			out[k] = convert(t, item)
		}
		return out
	case []any:
		items := make([]codecs.Fields, len(x))
		for i, item := range x {
			items[i] = convert(t, item).(map[string]any)
		}
		return items
	}
	return v
}

func TestTheLayoutWritersWriteGamayunsVectors(t *testing.T) {
	// The encoder writes the 140 payloads of Gamayun's vectors for these classes byte for byte (agreement with that
	// implementation), and each reads back by the client's table to its last bit. A start payload there gives t itself,
	// here the begin it comes from (start = 16 * CmFD - t).
	e := writer(t)
	raw, err := os.ReadFile(filepath.Join("testdata", "layout_payloads.json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Owner  []vector `json:"owner"`
		Remote []vector `json:"remote"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, owner := range []bool{true, false} {
		list := file.Remote
		if owner {
			list = file.Owner
		}
		for i, v := range list {
			name := fmt.Sprintf("owner=%v %d %s %s", owner, i, v.Class, v.Payload)
			p := fromJSON(t, v.Payload)
			if tv, ok := p["t"]; ok && e.Writable(v.Class) == "start" {
				p["start"] = v.FrameTime - tv.(int)
			}
			out := &bits.Writer{}
			if owner {
				err = e.WritePayload(out, v.Class, p, v.FrameTime, v.FrameMS)
			} else {
				err = statescript.WriteRemotePayload(e, out, v.Class, p, v.Full, 0)
			}
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			got, _ := out.Bytes()
			if hex.EncodeToString(got) != v.Bytes || out.Len() != v.Bits {
				t.Errorf("%s: %x (%d bits), want %s (%d bits)", name, got, out.Len(), v.Bytes, v.Bits)
			}
			r := bits.NewReader(got)
			d := &decode.Decoder{Codecs: e.Codecs}
			if _, err := d.ReadPayload(r, decode.PayloadParams{Class: v.Class, FrameTime: v.FrameTime, FrameMS: v.FrameMS, Owner: owner, Full: v.Full}); err != nil {
				t.Errorf("%s: read: %v", name, err)
			} else if r.Pos() != out.Len() {
				t.Errorf("%s: read %d of %d bits", name, r.Pos(), out.Len())
			}
			count++
		}
	}
	if count != 140 {
		t.Errorf("%d vectors, want 140", count)
	}
}

func TestTheTeleportStateIsSentWithItsDueTimeAndDestination(t *testing.T) {
	// STUStatescriptStateTeleportOverDuration (Sombra's Translocator glide 0xC19 n18, also 0xC51 n9 and 0x1408 n180): the client's writer
	// sends the due time, the bit +0x1fb, a 1, the destination +0x1d0 and the path start +0x1c0 (the getter lerps
	// from it; sent as 0 the client drew Sombra's glide from the map origin, wh2); the encoder sends the same.
	e := encoder(t)
	if got := e.Family(stuname.STUStatescriptStateTeleportOverDuration); got != "two_vectors+s64" {
		t.Fatalf("family %q, want two_vectors+s64 (withheld)", got)
	}
	p := statescript.Payload{"due": 12345, "a": 0, "b": 1, "dest": expr.Vec3{X: 1, Y: 2, Z: 3}, "from": expr.Vec3{X: 4, Y: 5, Z: 6}}
	out := &bits.Writer{}
	if err := e.WritePayload(out, stuname.STUStatescriptStateTeleportOverDuration, p, 16080, 16); err != nil {
		t.Fatal(err)
	}
	r := bits.NewReader(func() []byte { b, _ := out.Bytes(); return b }())
	if due := r.Bits(64); due != 12345 {
		t.Errorf("due %d, want 12345", due)
	}
	if a, b := r.Bits(1), r.Bits(1); a != 0 || b != 1 {
		t.Errorf("bits a=%d b=%d, want 0 1", a, b)
	}
	for i, want := range []float32{1, 2, 3, 4, 5, 6} {
		if got := r.F32(); got != want {
			t.Errorf("v[%d] = %v, want %v", i, got, want)
		}
	}
}

// The game speed STUStatescriptStateScaleTime (Control's round end 0xEC2 pos 149, a match's end 0x181E pos 0) is sent, not withheld: its
// enter and exit keep the mirrored tick while the client applies the server's record of the state (
// READ), so the server's begin and end ticks reach the client's list entry. The mirror reads which (1 bit) then
// the 32-bit tick.
func TestTheGameSpeedIsSentWithItsTick(t *testing.T) {
	e := encoder(t)
	if got := e.Family("STUStatescriptStateScaleTime"); got != "value_slot" {
		t.Fatalf("family %q, want value_slot", got)
	}
	for _, c := range []struct {
		which bool
		tick  int
	}{{true, 123456}, {false, 123546}} {
		out := &bits.Writer{}
		if err := e.WritePayload(out, "STUStatescriptStateScaleTime", statescript.Payload{"which": c.which, "value": c.tick}, 16080, 16); err != nil {
			t.Fatal(err)
		}
		r := bits.NewReader(func() []byte { b, _ := out.Bytes(); return b }())
		if which, tick := r.Bits(1) == 1, int(r.Bits(32)); which != c.which || tick != c.tick {
			t.Errorf("read which=%v tick=%d, want %v %d", which, tick, c.which, c.tick)
		}
	}
}
