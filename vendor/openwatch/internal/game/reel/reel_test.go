// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package reel

import (
	"bytes"
	"encoding/hex"
	"path/filepath"
	"slices"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

func TestRecordingFrameMovementAllocationBudget(t *testing.T) {
	var out bits.Writer
	f := Frame{Tick: 100}
	for i := range 12 {
		f.Records = append(f.Records, &world.EntityUpdate{
			Entity:   uint32(0xA0000101 + i<<8),
			Movement: &world.Movement{Position: [3]float64{float64(i), 0, 3}},
		})
	}
	allocs := testing.AllocsPerRun(100, func() {
		if _, n, err := framePayload(&out, f, 0, 0, nil); err != nil || n != len(f.Records) {
			t.Fatalf("frame has %d records, error %v", n, err)
		}
	})
	if allocs > 2 {
		t.Fatalf("reel movement frame: %.0f allocs, want at most 2", allocs)
	}
}

func testReel(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7 + i>>8)
	}
	return b
}

// The acceptance vector of the client's piece table: transfer 7, a 2,100-byte
// reel, three bodies headed 070000000004, 070001000004, 070002003400; fed out of order, with a duplicate, they assemble.
func TestSplitMakesTheClientsVectorAndAssemblesOutOfOrder(t *testing.T) {
	t.Parallel()
	r := testReel(2100)
	bodies, err := Split(7, r)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"070000000004", "070001000004", "070002003400"}
	if len(bodies) != len(want) {
		t.Fatalf("%d bodies, want %d", len(bodies), len(want))
	}
	for i, w := range want {
		if got := hex.EncodeToString(bodies[i][:PieceHead]); got != w {
			t.Errorf("body %d head %s, want %s", i, got, w)
		}
	}
	got, err := Assemble(len(r), len(bodies), [][]byte{bodies[2], bodies[0], bodies[0], bodies[1]})
	if err != nil || !bytes.Equal(got, r) {
		t.Fatalf("assembled %d bytes (err %v), want the reel", len(got), err)
	}
}

func TestPiecesRefuseWhatTheClientMishandles(t *testing.T) {
	t.Parallel()
	if _, err := Split(1, nil); err == nil {
		t.Error("an empty reel was split")
	}
	if _, err := (Piece{Transfer: 0x8000}).Body(); err == nil {
		t.Error("a transfer above 0x7fff was written")
	}
	if _, err := (Piece{Transfer: 1, Data: make([]byte, PieceMax+1)}).Body(); err == nil {
		t.Error("a piece over 1024 bytes was written")
	}
	b, _ := Piece{Transfer: 1, Index: 2, Data: []byte{1, 2, 3}}.Body()
	if _, err := ParsePiece(b[:len(b)-1]); err == nil {
		t.Error("a short body was read")
	}
	if _, err := ParsePiece(append(b, 0)); err == nil {
		t.Error("a body with trailing bytes was read")
	}
	if p, err := ParsePiece(b); err != nil || p.Index != 2 || !bytes.Equal(p.Data, []byte{1, 2, 3}) {
		t.Errorf("round trip %+v %v", p, err)
	}
	ids := &IDs{next: IDMax - 1}
	if id, ok := ids.Next(); !ok || id != IDMax {
		t.Errorf("last id %d %v", id, ok)
	}
	if _, ok := ids.Next(); ok {
		t.Error("an id past 0x7fff was given")
	}
}

func loadCodec(t *testing.T) *messages.Codec {
	t.Helper()
	c, err := messages.Load(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Skipf("no message schemas: %v", err)
	}
	return c
}

func field(m jamcodec.Message, path ...string) any {
	var v any = m
	for _, p := range path {
		mm, ok := v.(jamcodec.Message)
		if !ok {
			return nil
		}
		v = mm[p]
	}
	return v
}

func asInt(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case uint64:
		return int64(x)
	case int32:
		return int64(x)
	case uint32:
		return int64(x)
	case int16:
		return int64(x)
	case uint16:
		return int64(x)
	case int8:
		return int64(x)
	case uint8:
		return int64(x)
	case int:
		return int64(x)
	}
	return -1
}

// 25010, 25011 and 25012 encode with the game's instance schemas and read back with the fields the client's handlers take.
func TestReplayMessagesRoundTripThroughTheGameSchemas(t *testing.T) {
	t.Parallel()
	codec := loadCodec(t)
	a, _, err := Announce(9, KindKillCam, 42, testReel(3000))
	if err != nil {
		t.Fatal(err)
	}
	am, err := a.Message()
	if err != nil {
		t.Fatal(err)
	}
	cm, err := Candidate{Hero: guidname.HeroHanzo, Entity: 0x1234, ReplayID: 77}.Message()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		id    uint32
		value jamcodec.Message
		check map[string]int64
	}{
		{AnnouncementID, am, map[string]int64{"+0x88": 9, "+0x8C": 3, "+0x90": 3000, "+0x94": KindKillCam, "+0x98": 42}},
		{ViewpointID, Viewpoint{Killer: 0x5678}.Message(), map[string]int64{"+0x78/+0x0": 0x5678}},
		{CandidateID, cm, map[string]int64{"+0x78/+0x10": guidname.HeroHanzo, "+0x78/+0x74/+0x0": 0x1234, "+0x78/+0x84": 77, "+0x158": 0}},
	}
	for _, c := range cases {
		raw, err := codec.Encode(c.id, c.value)
		if err != nil {
			t.Fatalf("%d: encode: %v", c.id, err)
		}
		id, back, err := codec.ReadMessage(raw)
		if err != nil || id != c.id {
			t.Fatalf("%d: read back id %d err %v", c.id, id, err)
		}
		for path, want := range c.check {
			var parts []string
			for _, p := range bytes.Split([]byte(path), []byte("/")) {
				parts = append(parts, string(p))
			}
			if got := asInt(field(back, parts...)); got != want {
				t.Errorf("%d %s = %v, want %#x", c.id, path, field(back, parts...), want)
			}
		}
	}
}

type sent struct {
	order []string
	ids   []uint32
	parts [][]byte
	late  int // pieces that were not urgent
}

func (s *sent) QueueReliable(id uint32, _ jamcodec.Message) {
	s.order = append(s.order, "msg")
	s.ids = append(s.ids, id)
}
func (s *sent) QueuePiece(b []byte, urgent bool) {
	if !urgent {
		s.late++
	}
	s.order = append(s.order, "piece")
	s.parts = append(s.parts, b)
}

func TestKillCamGoesAnnouncementPiecesThenViewpoint(t *testing.T) {
	t.Parallel()
	s := &sent{}
	ids := &IDs{}
	r := testReel(2500)
	id, err := SendKillCam(s, ids, 5, Viewpoint{Killer: 0x101}, r)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"msg", "piece", "piece", "piece", "msg"}
	if len(s.order) != len(want) {
		t.Fatalf("order %v, want %v", s.order, want)
	}
	for i := range want {
		if s.order[i] != want[i] {
			t.Fatalf("order %v, want %v", s.order, want)
		}
	}
	if s.late != 0 {
		t.Fatalf("%d of the kill cam's pieces are not urgent", s.late)
	}
	if s.ids[0] != AnnouncementID || s.ids[1] != ViewpointID {
		t.Fatalf("messages %v", s.ids)
	}
	if got, err := Assemble(len(r), 3, s.parts); err != nil || !bytes.Equal(got, r) || id != 1 {
		t.Fatalf("pieces do not assemble (id %d): %v", id, err)
	}
	if id2, _ := SendKillCam(s, ids, 6, Viewpoint{}, r); id2 == id {
		t.Fatal("a transfer id was reused")
	}
}

// The Play of the Game goes to every player at once and is not shown at once: its pieces give way to a kill cam's.
func TestThePlayOfTheGamesPiecesAreNotUrgent(t *testing.T) {
	t.Parallel()
	s := &sent{}
	if _, err := SendPOTG(s, &IDs{}, Candidate{Hero: guidname.HeroHanzo, POTG: true, Entity: 0x101, ReplayID: 5}, testReel(2500)); err != nil {
		t.Fatal(err)
	}
	if len(s.parts) != 3 || s.late != 3 {
		t.Fatalf("%d of %d pieces are not urgent, want all 3", s.late, len(s.parts))
	}
}

func TestRecorderKeepsTheLastTicksPerViewer(t *testing.T) {
	t.Parallel()
	r := NewRecorder[int](3)
	for tick := 1; tick <= 5; tick++ {
		r.Add(1, tick, tick*10)
		r.Add(2, tick, -tick)
	}
	r.Add(1, 5, 51)
	ticks, recs := r.Window(1, 0, 100)
	if len(ticks) != 3 || ticks[0] != 3 || ticks[2] != 5 || len(recs[2]) != 2 || recs[2][1] != 51 {
		t.Fatalf("viewer 1: ticks %v records %v", ticks, recs)
	}
	if ticks, _ := r.Window(2, 4, 4); len(ticks) != 1 || ticks[0] != 4 {
		t.Fatalf("viewer 2 window: %v", ticks)
	}
	r.Forget(1)
	if ticks, _ := r.Window(1, 0, 100); ticks != nil {
		t.Fatal("a forgotten viewer kept records")
	}
}

// Catches: the ring (Recorder.Add) showing its readers (Window, since) other frames or another order than the list it replaced,
// which moved the whole window down at each drop, once it has dropped many times over, with joins and a tick that goes back; or
// the views (Views.Add) letting go of other entities or keys than the walk over every held entity did, at the first add of a tick:
// a destroy Keep ticks old, not one whose entity was created again since.
func TestTheRingAndTheSweepKeepWhatTheWholeWalksKept(t *testing.T) {
	t.Parallel()
	const keep = 5
	same := func(a, b []ticked[int]) bool {
		return slices.EqualFunc(a, b, func(x, y ticked[int]) bool { return x.tick == y.tick && slices.Equal(x.records, y.records) })
	}
	r, v := NewRecorder[int](keep), NewViews(keep)
	var list []ticked[int]
	type held struct{ destroyed int }
	live, keyed, swept := map[uint32]*held{}, map[uint32]bool{}, 0
	x := uint32(7)
	for step := range 600 {
		x = x*1103515245 + 12345
		tick := step / 3 // three adds a tick: the second and third join the first
		if step%97 == 50 {
			tick -= 4 // back
		}
		r.Add(1, tick, step)
		if n := len(list); n > 0 && list[n-1].tick == tick {
			list[n-1].records = append(list[n-1].records, step)
		} else if n == 0 || list[n-1].tick < tick {
			list = append(list, ticked[int]{tick: tick, records: []int{step}})
		}
		drop := 0
		for drop < len(list) && list[drop].tick <= tick-keep {
			drop++
		}
		list = append(list[:0], list[drop:]...)
		ticks, records := r.Window(1, -1, 1<<20)
		window := make([]ticked[int], len(ticks))
		for i := range ticks {
			window[i] = ticked[int]{tick: ticks[i], records: records[i]}
		}
		tail := slices.DeleteFunc(slices.Clone(list), func(f ticked[int]) bool { return f.tick <= tick-2 })
		if !same(window, list) || !same(r.since(1, tick-2), tail) {
			t.Fatalf("step %d: window %v since %v, the list %v", step, window, r.since(1, tick-2), list)
		}

		e := x>>16%8 + 1
		u := world.NewEntityUpdate(e)
		u.Op = world.OpDestroy
		if x>>8&1 == 0 {
			u.Op = world.OpCreate
		}
		v.Add(1, tick, u)
		if u.Op == world.OpCreate {
			v.Key(1, tick, e, 0, nil)
			live[e], keyed[e] = &held{}, true
		} else if a := live[e]; a != nil && a.destroyed == 0 {
			a.destroyed = tick
		}
		if swept != tick {
			for id, a := range live {
				if a.destroyed != 0 && a.destroyed <= tick-keep {
					delete(live, id)
					delete(keyed, id)
				}
			}
			swept = tick
		}
		for id := uint32(1); id <= 8; id++ {
			a, walked := live[id]
			got, holds := v.live[1][id]
			_, key := v.keys[1][id]
			if walked != holds || holds && got.destroyed != a.destroyed || key != keyed[id] {
				t.Fatalf("step %d tick %d entity %d: held %v key %v, the walk held %v key %v", step, tick, id, holds, key, walked, keyed[id])
			}
		}
	}
}

func TestKillCamSecondsFollowsTheDeathScript(t *testing.T) {
	t.Parallel()
	if KillCamSeconds(10) != 7 || KillCamSeconds(20) != 10.5 {
		t.Fatalf("%v %v", KillCamSeconds(10), KillCamSeconds(20))
	}
}

// TestTheCandidateNamesTheHighlightIntro: 25012's record carries the star's highlight intro at +0x38, which the client's preload
// IsA-tests against STUUnlock_POTGAnimation and loads with the hero (fail-without: no +0x38, so the
// intro had only the hero's fallback, not the player's pose); a candidate without one leaves the field out.
func TestTheCandidateNamesTheHighlightIntro(t *testing.T) {
	t.Parallel()
	m, err := Candidate{Hero: guidname.HeroHanzo, Intro: 0x0250000000000123, Entity: 0x1234, ReplayID: 7}.Message()
	if err != nil {
		t.Fatal(err)
	}
	if got := m["+0x78"].(jamcodec.Message)["+0x38"]; got != uint64(0x0250000000000123) {
		t.Errorf("+0x38 = %v, want the intro", got)
	}
	m, err = Candidate{Hero: guidname.HeroHanzo, Entity: 0x1234, ReplayID: 7}.Message()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m["+0x78"].(jamcodec.Message)["+0x38"]; ok {
		t.Errorf("+0x38 set without an intro")
	}
}

// TestTheCandidateNamesTheStar: 25012's record carries the star's account name at +0x90, the string the POTG overlay's data
// method puts in UI var AccountName 0x5FE5 (fail-without: no +0x90, so the client fell back to the hero's name and the
// banner read "SOLDIER: 76 AS SOLDIER: 76"); it encodes with the game's schema and reads back.
func TestTheCandidateNamesTheStar(t *testing.T) {
	t.Parallel()
	m, err := Candidate{Hero: guidname.HeroHanzo, Name: "Alpha", Entity: 0x1234, ReplayID: 7}.Message()
	if err != nil {
		t.Fatal(err)
	}
	codec := loadCodec(t)
	raw, err := codec.Encode(CandidateID, m)
	if err != nil {
		t.Fatal(err)
	}
	_, back, err := codec.ReadMessage(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := field(back, "+0x78", "+0x90"); got != "Alpha" {
		t.Errorf("+0x78/+0x90 = %#v, want the star's name", got)
	}
	m, _ = Candidate{Hero: guidname.HeroHanzo, Entity: 0x1234, ReplayID: 7}.Message()
	if _, ok := m["+0x78"].(jamcodec.Message)["+0x90"]; ok {
		t.Errorf("+0x90 set without a name")
	}
}

// TestTheCandidateIsThePlayOfTheGame: 25012's record sets +0x8C, the byte copies into UI var 0x1D24 (the overlay's IsPotG),
// so the banner reads PLAY OF THE GAME (fail-without: +0x8C absent = 0, the banner read HIGHLIGHT); it encodes and reads back.
func TestTheCandidateIsThePlayOfTheGame(t *testing.T) {
	t.Parallel()
	m, err := Candidate{Hero: guidname.HeroHanzo, POTG: true, Entity: 0x1234, ReplayID: 7}.Message()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := loadCodec(t).Encode(CandidateID, m)
	if err != nil {
		t.Fatal(err)
	}
	_, back, err := loadCodec(t).ReadMessage(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := field(back, "+0x78", "+0x8C"); got != true && asInt(got) != 1 {
		t.Errorf("+0x78/+0x8C = %v, want 1", field(back, "+0x78", "+0x8C"))
	}
}

// TestTheCandidatePosesTheIntro: 25012's record carries the intro's pose, the position +0x50, forward +0x5C and up +0x68 that
// 0x3B6 n17's CosmeticEntity takes through STUConfigVarHighlightGetPosition / STUConfigVarHighlightGetFacing / STUConfigVarHighlightGetUp
// (fail-without: none sent, forward and up zero, the intro drew no hero); it encodes with the game's schema and reads back.
func TestTheCandidatePosesTheIntro(t *testing.T) {
	t.Parallel()
	pose := &Pose{At: [3]float64{12.5, 3, -40.25}, Forward: [3]float64{1, 0, 0}, Up: [3]float64{0, 1, 0}}
	m, err := Candidate{Hero: guidname.HeroHanzo, Skin: guidname.SkinThemeSoldier76Classic, POTG: true, Entity: 0x1234, ReplayID: 7, Pose: pose}.Message()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := loadCodec(t).Encode(CandidateID, m)
	if err != nil {
		t.Fatal(err)
	}
	_, back, err := loadCodec(t).ReadMessage(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		off  string
		want [3]float64
	}{{"+0x50", pose.At}, {"+0x5C", pose.Forward}, {"+0x68", pose.Up}} {
		for i, k := range []string{"+0x0", "+0x4", "+0x8"} {
			if got := field(back, "+0x78", c.off, k); got != c.want[i] && got != float32(c.want[i]) {
				t.Errorf("+0x78/%s/%s = %#v, want %g", c.off, k, got, c.want[i])
			}
		}
	}
	if got := asInt(field(back, "+0x78", "+0x18")); got != guidname.SkinThemeSoldier76Classic {
		t.Errorf("+0x78/+0x18 = %#x, want the skin theme", got)
	}
	if m, _ := (Candidate{Hero: 1}).Message(); m["+0x78"].(jamcodec.Message)["+0x50"] != nil {
		t.Error("+0x50 set without a pose")
	}
}
