// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package world

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/testutil"
)

type bitsHex struct {
	Bits int    `json:"bits"`
	Hex  string `json:"hex"`
}

type movementJSON struct {
	Position       [3]float64 `json:"position"`
	Yaw            int        `json:"yaw"`
	Pitch          int        `json:"pitch"`
	Velocity       [3]float64 `json:"velocity"`
	Flags          uint32     `json:"flags"`
	Throttles      [2]int     `json:"throttles"`
	InputFrame     *int       `json:"input_frame"`
	InputThrottles [2]int     `json:"input_throttles"`
	AirTicks       int        `json:"air_ticks"`
	Gravity        float64    `json:"gravity"`
	Frame          *int       `json:"frame"`
	CrouchFrame    *int       `json:"crouch_frame"`
	Spring         [2]int     `json:"spring"`
	SpringSpeed    float64    `json:"spring_speed"`
	Fall           float64    `json:"fall"`
}

func (m *movementJSON) state() *Movement {
	if m == nil {
		return nil
	}
	return &Movement{
		Position: m.Position, Yaw: m.Yaw, Pitch: m.Pitch, Velocity: m.Velocity, Flags: m.Flags, Throttles: m.Throttles,
		InputFrame: m.InputFrame, InputThrottles: m.InputThrottles, AirTicks: m.AirTicks, Gravity: m.Gravity,
		Frame: m.Frame, CrouchFrame: m.CrouchFrame, Spring: m.Spring, SpringSpeed: m.SpringSpeed, Fall: m.Fall,
	}
}

type componentJSON struct {
	Index int               `json:"index"`
	Raw   []json.RawMessage `json:"values"`
}

type frameEntity struct {
	Entity     uint32          `json:"entity"`
	Op         int             `json:"op"`
	Movement   *movementJSON   `json:"movement"`
	Components []componentJSON `json:"components"`
	Definition uint64          `json:"definition"`
	Chunk      *bitsHex        `json:"chunk"`
	Ch2        *bitsHex        `json:"ch2"`
}

type frameCase struct {
	Tick     uint32        `json:"tick"`
	Ack      uint32        `json:"ack"`
	Entities []frameEntity `json:"entities"`
	Reliable [][]any       `json:"reliable"`
	Hex      string        `json:"hex"`
	Error    string        `json:"error"`
}

type vectors struct {
	Frames []frameCase `json:"frames"`
}

// load reads the game link's wire vectors, which are kept in the messages package's test data.
func load(t *testing.T) vectors {
	t.Helper()
	var v vectors
	testutil.LoadJSONNumbers(t, "../../messages/testdata/gamewire", &v)
	return v
}

// typed turns a JSON field value into the Go value its kind takes.
func typed(kind string, raw json.RawMessage) any {
	if string(raw) == "null" {
		return nil
	}
	num := func() json.Number {
		var n json.Number
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if err := d.Decode(&n); err != nil {
			panic(err)
		}
		return n
	}
	switch {
	case kind == "id" || kind == "u64":
		n, _ := strconv.ParseUint(num().String(), 10, 64)
		return n
	case kind == "dbid":
		var halves [2]json.Number
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		_ = d.Decode(&halves)
		lo, _ := strconv.ParseUint(halves[0].String(), 10, 64)
		hi, _ := strconv.ParseUint(halves[1].String(), 10, 64)
		return DBID{lo, hi}
	case kind == "string":
		var s string
		_ = json.Unmarshal(raw, &s)
		return s
	case strings.HasPrefix(kind, "blob:"):
		var s string
		_ = json.Unmarshal(raw, &s)
		b, _ := hex.DecodeString(s)
		return b
	case kind == "lease[]":
		var blocks [][5]json.Number
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		_ = d.Decode(&blocks)
		out := []LeaseBlock{}
		for _, b := range blocks {
			def, _ := strconv.ParseUint(b[0].String(), 10, 64)
			a, _ := strconv.ParseUint(b[1].String(), 10, 32)
			c, _ := strconv.ParseUint(b[2].String(), 10, 32)
			e, _ := strconv.ParseUint(b[3].String(), 10, 32)
			f, _ := strconv.ParseUint(b[4].String(), 10, 8)
			out = append(out, LeaseBlock{def, uint32(a), uint32(c), uint32(e), uint8(f)})
		}
		return out
	case kind == "u32[]":
		var list []uint32
		_ = json.Unmarshal(raw, &list)
		return append([]uint32{}, list...)
	case kind == "f32":
		f, _ := num().Float64()
		return float32(f)
	case strings.HasPrefix(kind, "s"):
		n, _ := strconv.ParseInt(num().String(), 10, 64)
		return n
	default:
		n, _ := strconv.ParseUint(num().String(), 10, 64)
		return n
	}
}

func components(t *testing.T, list []componentJSON) Components {
	t.Helper()
	out := Components{}
	for _, c := range list {
		fields, known := componentFields[c.Index]
		if !known || len(c.Raw) > len(fields) {
			t.Fatalf("component %d with %d values is not in the field table", c.Index, len(c.Raw))
		}
		values := make([]any, len(c.Raw))
		for i, raw := range c.Raw {
			values[i] = typed(fields[i], raw)
		}
		out = append(out, Component{Index: c.Index, Values: values})
	}
	return out
}

// refused reports whether err is the refusal the vectors name; the code's own message may carry a prefix.
func refused(err error, want string) bool {
	return err != nil && strings.HasSuffix(err.Error(), want)
}

// writerOf is the first b.Bits bits of b.Hex.
func writerOf(t *testing.T, b *bitsHex) *bits.Writer {
	t.Helper()
	data, err := hex.DecodeString(b.Hex)
	if err != nil || len(data)*8 < b.Bits {
		t.Fatalf("the vectors hold %q for %d bits", b.Hex, b.Bits)
	}
	w := &bits.Writer{}
	for i := 0; i < b.Bits; i++ {
		w.Bit(data[i/8]>>(i%8)&1 == 1)
	}
	return w
}

// Frame writes each frame of the vectors, with its reliable messages and the entity updates it carries (statescript
// chunks, projectile bits, movement records, creates, updates and destroys), to the bytes the vectors hold, and refuses a
// frame where the vectors refuse it, for the reason they give. The vectors were made by an implementation, the retired
// Python server, so a pass holds the frame writer to that implementation's output and says nothing of the client.
// Catches: a world frame of ours that is not the other implementation's.
// Oracle: more than 80 whole frames of gamewire.json (ow-private-server@0ce61e97d6).
func TestFramesMatchTheVectors(t *testing.T) {
	cases := load(t).Frames
	if len(cases) < 80 {
		t.Fatalf("only %d frames in the vectors", len(cases))
	}
	var written, refusedFrames int
	for i, c := range cases {
		var entities []*EntityUpdate
		for _, e := range c.Entities {
			u := NewEntityUpdate(e.Entity)
			u.Op = e.Op
			u.Movement = e.Movement.state()
			if e.Chunk != nil {
				u.Chunk = writerOf(t, e.Chunk)
			}
			if e.Ch2 != nil {
				u.Ch2 = writerOf(t, e.Ch2)
			}
			comps, def := components(t, e.Components), e.Definition
			switch e.Op {
			case OpCreate:
				u.Build = func(origin int) (*Record, error) { return Create(origin, def, comps, DefaultCreate()) }
			case OpUpdate:
				u.Build = func(origin int) (*Record, error) { return Update(origin, comps) }
			}
			entities = append(entities, u)
		}
		var reliable []messages.Reliable
		for _, r := range c.Reliable {
			if len(r) != 2 {
				t.Fatalf("frame %d: a reliable message of the vectors is not a sequence number and bytes: %v", i, r)
			}
			seq, isNumber := r[0].(json.Number)
			text, isText := r[1].(string)
			if !isNumber || !isText {
				t.Fatalf("frame %d: a reliable message of the vectors is not a sequence number and bytes: %v", i, r)
			}
			n, err := seq.Int64()
			if err != nil {
				t.Fatalf("frame %d: %v", i, err)
			}
			body, err := hex.DecodeString(text)
			if err != nil {
				t.Fatalf("frame %d: %v", i, err)
			}
			reliable = append(reliable, messages.Reliable{Seq: uint32(n), Message: body})
		}
		got, err := Frame(c.Tick, c.Ack, reliable, nil, entities)
		if c.Error != "" {
			if !refused(err, c.Error) {
				t.Errorf("frame %d: the vectors refuse it (%s), the code gave %v", i, c.Error, err)
			}
			refusedFrames++
			continue
		}
		if err != nil {
			t.Errorf("frame %d: %v", i, err)
			continue
		}
		if hex.EncodeToString(got) != c.Hex {
			t.Errorf("frame %d: %d bytes differ from the vectors' %d bytes\n got  %x\n want %s", i, len(got), len(c.Hex)/2, got, c.Hex)
		}
		written++
	}
	t.Logf("%d frames: %d as the vectors have them, %d refused as they refuse them", len(cases), written, refusedFrames)
}

// A create with a movement block must name its frame: the client takes a later record of the entity only above the
// create's state's frame, so the old default (one frame back, 0xFFFFFFFE) froze every entity
// that moved after its create. DefaultCreate names none and Create refuses it; CreateFrameBack(f) puts the state at f.
func TestACreateWithAMovementBlockNamesItsFrame(t *testing.T) {
	t.Parallel()
	o := DefaultCreate()
	if _, err := Create(0, guidname.EntityTracer, nil, o); err != nil {
		t.Fatalf("a create without a movement block: %v", err)
	}
	o.Movement = &Movement{Position: [3]float64{1, 2, 3}}
	if _, err := Create(0, guidname.EntityTracer, nil, o); err != ErrCreateFrame {
		t.Fatalf("a create with a movement block and no frame: got %v, want ErrCreateFrame", err)
	}
	for _, frame := range []int{0, 1, 77, 1 << 20} {
		if back := CreateFrameBack(frame); uint32(CreateBase)-uint32(back) != uint32(frame) {
			t.Fatalf("CreateFrameBack(%d) = %d puts the state at %d", frame, back, uint32(CreateBase)-uint32(back))
		}
	}
	o.FrameBack = CreateFrameBack(77)
	if _, err := Create(0, guidname.EntityTracer, nil, o); err != nil {
		t.Fatalf("a create at frame 77: %v", err)
	}
}

// A frame leaves out unwritten the entities that cannot fit and stops at its count. For queues of 16 to 2048 updates it writes
// the same bytes, sends and drops the same updates, calls the same builds at the same bits and fails on the same update as the
// loop that wrote every update it reached.
// Oracle: frameFitBefore, that loop.
func TestAFrameLeavesOutUnwrittenWhatCannotFit(t *testing.T) {
	t.Parallel()
	var cut, full, oversized, failed int
	for seed := range uint64(40) {
		r := rand.New(rand.NewPCG(seed, 1))
		for _, n := range []int{16, 64, 256, 1024, 2048} {
			tick, ack := r.Uint32N(1<<24), r.Uint32()
			var calls []string
			list := pileUp(r, n, tick, seed%4 == 3, &calls)
			var reliable []messages.Reliable
			var unreliable [][]byte
			if r.IntN(3) == 0 {
				for range 1 + r.IntN(3) {
					reliable = append(reliable, messages.Reliable{Seq: r.Uint32(), Message: randomBytes(r, 1+r.IntN(40))})
				}
			}
			if r.IntN(5) == 0 {
				unreliable = append(unreliable, randomBytes(r, 1+r.IntN(40)))
			}
			breaks := make([]BreakByte, r.IntN(MaxBreakBytes+1))
			for i := range breaks {
				breaks[i] = BreakByte{Index: uint8(r.Uint32()), Value: uint8(r.Uint32())}
			}
			dilation, maxBytes := Dilation(r.IntN(16)), []int{30, 60, 300, 1200, 1200, 4000}[r.IntN(6)]
			want, wantErr := frameFitBefore(tick, ack, dilation, reliable, unreliable, list, breaks, maxBytes)
			plain := calls
			calls = nil
			got, err := FrameFitBreaks(tick, ack, dilation, reliable, unreliable, list, breaks, maxBytes)
			if fmt.Sprint(err) != fmt.Sprint(wantErr) || !bytes.Equal(got.Payload, want.Payload) || !slices.Equal(got.Sent, want.Sent) ||
				!slices.Equal(got.Oversized, want.Oversized) || !slices.Equal(calls, plain) {
				t.Fatalf("seed %d, %d updates, %d bytes: %v, sent %v, oversized %v, %d builds; want %v, sent %v, oversized %v, %d builds",
					seed, n, maxBytes, err, got.Sent, got.Oversized, len(calls), wantErr, want.Sent, want.Oversized, len(plain))
			}
			switch {
			case wantErr != nil:
				failed++
			case len(want.Sent) == MaxEntities:
				full++
			case len(want.Sent) < n:
				cut++
			}
			if len(want.Oversized) > 0 {
				oversized++
			}
		}
	}
	if cut == 0 || full == 0 || oversized == 0 || failed == 0 {
		t.Fatalf("%d cut frames, %d full counts, %d with oversized updates, %d failed: each kind needs a case", cut, full, oversized, failed)
	}
	t.Logf("%d cut frames, %d full counts, %d with oversized updates, %d failed", cut, full, oversized, failed)
}

// frameFitBefore is FrameFitBreaks as it was: it writes every entity it reaches, also after the frame is full.
func frameFitBefore(tick, ack uint32, dilation Dilation, reliable []messages.Reliable, unreliable [][]byte, entities []*EntityUpdate, breaks []BreakByte, maxBytes int) (Written, error) {
	out, body, w := &bits.Writer{}, &bits.Writer{}, &bits.Writer{}
	if err := writeHead(out, tick, ack, dilation, reliable, unreliable, breaks); err != nil {
		return Written{}, err
	}
	start := out.Len() + 7 // the entities start after their count
	room := 8*maxBytes - start
	if room < 0 {
		return Written{}, ErrNoRoom
	}
	alone := len(reliable) == 0 && len(unreliable) == 0
	var written Written
	leftOut := map[uint32]bool{}
	for k, item := range entities {
		if len(written.Sent) == MaxEntities || leftOut[item.Entity] {
			leftOut[item.Entity] = true
			continue
		}
		w.Reset()
		if err := writeEntity(w, start+body.Len(), item, &tick); err != nil {
			return Written{}, err
		}
		if body.Len()+w.Len() > room {
			leftOut[item.Entity] = true
			if alone && len(written.Sent) == 0 {
				written.Oversized = append(written.Oversized, k)
			}
			continue
		}
		body.Append(w)
		written.Sent = append(written.Sent, k)
	}
	out.Bits(uint64(len(written.Sent)), 7)
	out.Append(body)
	payload, err := out.Bytes()
	if err != nil {
		return Written{}, err
	}
	written.Payload = payload
	return written, nil
}

// pileUp is n updates of a queue that piled up, over one entity to n of them: chunks of every size, some with byte views, ch2
// records, destroys, creates and updates that build records, movement records with or without a chunk and, when bad, a few
// whose writing fails. Each build call goes in calls.
func pileUp(r *rand.Rand, n int, tick uint32, bad bool, calls *[]string) []*EntityUpdate {
	ids := make([]uint32, 1+r.IntN(n))
	for i := range ids {
		ids[i] = uint32(r.IntN(4))<<29 | r.Uint32N(1<<[]int{8, 16, 29}[r.IntN(3)])
	}
	small := r.IntN(3) == 0 // more updates fit than a frame counts
	size := func() int {
		switch {
		case small || r.IntN(8) == 0:
			return 1 + r.IntN(24)
		case r.IntN(8) == 0:
			return 2000 + r.IntN(8000)
		}
		return 100 + r.IntN(600)
	}
	stream := func(size int) *bits.Writer {
		w := &bits.Writer{}
		for size > 0 {
			k := min(size, 1+r.IntN(32))
			w.Bits(r.Uint64N(1<<k), k)
			if size -= k; r.IntN(6) == 0 {
				w.AlignLater()
			}
		}
		return w
	}
	list := make([]*EntityUpdate, n)
	for k := range list {
		u := &EntityUpdate{Entity: ids[r.IntN(len(ids))]}
		switch x := r.IntN(10); {
		case x < 5:
			u.Chunk = stream(size())
		case x == 5:
			u.Ch2 = stream(1 + r.IntN(100))
			if r.IntN(2) == 0 {
				u.Chunk = stream(size())
			}
		case x == 6:
			u.Op = OpDestroy
			if r.IntN(3) == 0 {
				u.Chunk = stream(size())
			}
		case x == 7:
			frame := int(tick) - r.IntN(4)
			u.Movement = &Movement{Frame: &frame}
			if r.IntN(3) == 0 {
				u.Chunk = stream(size())
			}
		default:
			u.Op = OpCreate + r.IntN(2)
			length, seed := size(), r.Uint64()
			u.Build = func(origin int) (*Record, error) {
				out, b := NewRecord(origin), rand.New(rand.NewPCG(seed, 0))
				for left := length; left > 0; left -= 32 {
					k := min(left, 32)
					out.Bits(b.Uint64N(1<<k), k)
					out.Pad() // its length depends on where it starts
				}
				return out, out.Err()
			}
		}
		if bad && r.IntN(n/4) == 0 {
			switch u.Movement = nil; r.IntN(4) {
			case 0:
				u.Op, u.Build = OpUpdate, nil // nothing to build
			case 1:
				u.Op, u.Build = OpCreate, func(int) (*Record, error) { return nil, fmt.Errorf("the build of %d fails", k) }
			case 2:
				frame := int(tick) + 1 + r.IntN(3) // past the packet frame
				u.Movement = &Movement{Frame: &frame}
				if r.IntN(2) == 0 {
					u.Chunk = stream(8*4000 + r.IntN(8000)) // more than any frame holds: only writing it finds the movement fails
				}
			case 3:
				u.Op, u.Build = OpCreate, func(origin int) (*Record, error) {
					out := NewRecord(origin)
					for range 1 << 9 {
						out.Bits(0, 32)
					}
					return out, nil // too long for its length
				}
			}
		}
		if build := u.Build; build != nil {
			u.Build = func(origin int) (*Record, error) {
				*calls = append(*calls, fmt.Sprintf("%d at %d", k, origin))
				return build(origin)
			}
		}
		list[k] = u
	}
	return list
}

func randomBytes(r *rand.Rand, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = byte(r.Uint32())
	}
	return out
}

// TestAnyOriginRecordIsTheRecordOfEachOrigin pads a record made at AnyOrigin for each origin and compares it with the record made there.
func TestAnyOriginRecordIsTheRecordOfEachOrigin(t *testing.T) {
	make := func(origin int) *Record {
		o := DefaultCreate()
		o.Movement = &Movement{Position: [3]float64{1, 2, 3}, Yaw: 700}
		o.FrameBack = CreateFrameBack(400)
		r, err := Create(origin, 0x40000000000002F, Components{{Index: 26, Values: []any{uint64(0x1234)}}, {Index: 44, Values: []any{uint64(1), uint64(2), nil}}}, o)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	any := make(AnyOrigin)
	if !any.Movable() {
		t.Fatal("a record with only its own padding cannot be placed later")
	}
	for origin := range 24 {
		want, err1 := make(origin).Bytes()
		r := any.CopyAt(origin)
		got, err2 := r.Bytes()
		if err1 != nil || err2 != nil || !bytes.Equal(got, want) || r.Len() != make(origin).Len() || r.Definition != any.Definition {
			t.Fatalf("origin %d: %x (%d bits, %v), want %x (%v)", origin, got, r.Len(), err2, want, err1)
		}
	}
	again := any.CopyAt(AnyOrigin)
	if got, want := again.CopyAt(3), any.CopyAt(3); !again.Movable() || !got.Equal(&want.Writer) {
		t.Fatal("a copy at AnyOrigin is not the record") // a reel freezes a create that the replay froze before
	}
	any.AlignLater()
	if any.Movable() {
		t.Fatal("a record with a place its origin does not pad counts as movable")
	}
	if make(8).Movable() {
		t.Fatal("a record made at an origin counts as movable")
	}
}
