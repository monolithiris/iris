// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/binary"
	"math"
	"testing"

	"openwatch/internal/game/messages"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/jamcodec"
)

// captureRequest is the capture key's 21622 as the client writes it, field by field in the schema's layout: protocol 1
// (ClientOutInstance, from 21600) and offset 22, then +0x78 i32 request id, +0x7C i32, +0x80 f32, +0x84 f32, +0x88 i32, +0x8C
// bool (a byte of its own, the string after it starts a new one), +0x90 string, +0xB8 entity (u32).
func captureRequest(t *testing.T, codec *messages.Codec, request int32, entity uint32) jamcodec.Message {
	t.Helper()
	b := []byte{1, 22}
	b = binary.LittleEndian.AppendUint32(b, uint32(request))
	b = binary.LittleEndian.AppendUint32(b, 2)
	b = binary.LittleEndian.AppendUint32(b, math.Float32bits(10))
	b = binary.LittleEndian.AppendUint32(b, math.Float32bits(2))
	b = binary.LittleEndian.AppendUint32(b, 0)
	b = append(b, 1, 0)
	b = binary.LittleEndian.AppendUint32(b, entity)
	id, value, err := codec.ReadMessage(b)
	if err != nil || id != messages.HighlightRequestID {
		t.Fatalf("the client's 21622 reads as %d: %v", id, err)
	}
	return value
}

// answers is the 25018 answers a player's game was sent: requested, unavailable, and the UUID.
func answers(a *bench, p *Player) (out []reel.Answer) {
	for _, m := range sentOf(a, p, reel.HighlightAnswerID) {
		words := m["+0x80"].(jamcodec.Message)["+0x0"].([]any)
		out = append(out, reel.Answer{Request: int32(m["+0x78"].(int64)), UUID: [2]uint64{words[0].(uint64), words[1].(uint64)},
			Requested: m["+0x90"] == true, Unavailable: m["+0x92"] == true})
	}
	return out
}

// The capture key's request decodes from the client's layout, and is answered at once with 25018 naming its id and a UUID
// ("Highlight requested!"); within a tick or so the capture follows as 25015 with +0x8E (Recently Captured) under that UUID,
// 25014 for every player with a body, and a kind 3 reel keyed by it: the player's last 12 s from his own views, which the client's
// reader takes. A player whose views hold nothing is answered "unavailable"; a player without a game gets nothing.
func TestACaptureRequestIsAnsweredAndItsCaptureFollows(t *testing.T) {
	t.Parallel()
	a, ps, codec := highlightBench(t, 3)
	req := captureRequest(t, codec, 41, ps[0].entity)
	if jamcodec.IntAt(req, "+0x78") != 41 || jamcodec.MessageAt(req, "+0xB8")["+0x0"] != uint64(ps[0].entity) || req["+0x8C"] != true {
		t.Fatalf("21622 read back %v", req)
	}
	a.m.RequestHighlight(ps[0], req)
	asked := a.m.tick
	got := answers(a, ps[0])
	if len(got) != 1 || got[0].Request != 41 || !got[0].Requested || got[0].Unavailable || got[0].UUID == ([2]uint64{}) {
		t.Fatalf("25018 %+v", got)
	}
	a.run(0.1)
	infos := sentOf(a, ps[0], reel.HighlightID)
	if len(infos) != 1 {
		t.Fatalf("%d 25015 after the request, want the capture", len(infos))
	}
	rec := infos[0]["+0x78"].(jamcodec.Message)
	words := rec["+0x0"].(jamcodec.Message)["+0x0"].([]any)
	if rec["+0x8E"] != true || words[0] != got[0].UUID[0] || words[1] != got[0].UUID[1] || rec["+0x10"] != ps[0].heroGUID() {
		t.Fatalf("capture 25015 %v, want +0x8E under %X", rec, got[0].UUID)
	}
	if n := len(sentOf(a, ps[0], reel.HighlightHeroID)); n != 3 {
		t.Fatalf("%d 25014, want 3", n)
	}
	var size uint64
	for _, m := range sentOf(a, ps[0], reel.AnnouncementID) {
		key := m["+0x78"].(jamcodec.Message)["+0x0"].([]any)
		if m["+0x94"] == int64(reel.KindHighlight) && key[0] == got[0].UUID[0] && key[1] == got[0].UUID[1] {
			size = m["+0x90"].(uint64)
		}
	}
	if size == 0 {
		t.Fatal("no kind 3 transfer keyed by the answer's UUID")
	}
	data, err := a.m.cutReel(ps[0], ps[0].body, asked-captureTicks, asked, codec)
	if err != nil {
		t.Fatal(err)
	}
	r, err := servertest.ReadReelWith(data, codec)
	if err != nil || r.LastTick != uint64(asked) || r.LengthMS < 11500 || r.LengthMS > 12100 {
		t.Fatalf("the capture's window reads as %+v (%v), want 12 s ending at the request", r, err)
	}

	a.m.reels.Forget(ps[1].reelKey())
	a.m.RequestHighlight(ps[1], captureRequest(t, codec, 5, ps[1].entity))
	if got := answers(a, ps[1]); len(got) != 1 || got[0].Requested || !got[0].Unavailable {
		t.Fatalf("a player with nothing recorded was answered %+v, want unavailable", got)
	}
	ps[2].Attach(nil)
	a.m.RequestHighlight(ps[2], captureRequest(t, codec, 6, ps[2].entity))
	if n := len(a.m.top.capture.queue); n != 0 {
		t.Fatalf("%d captures queued for a player without a game", n)
	}
	a.run(0.1)
	if n := len(sentOf(a, ps[2], reel.HighlightID)); n != 0 {
		t.Fatalf("a player without a game was sent %d highlights", n)
	}
}

// A player gets three captures a round and 36 a match; past either the answer sets neither flag ("Highlight limit reached!")
// and nothing is cut. A new round (the mode's playing phase begun again) gives three more.
func TestCapturesStopAtThreeARoundAndThirtySixAMatch(t *testing.T) {
	t.Parallel()
	a, ps, codec := highlightBench(t, 1)
	p := ps[0]
	next := int32(0)
	ask := func() reel.Answer {
		next++
		a.m.RequestHighlight(p, captureRequest(t, codec, next, p.entity))
		got := answers(a, p)
		return got[len(got)-1]
	}
	newRound := func() {
		a.m.modePlay.playing = false
		a.m.captureRound()
		a.m.modePlay.playing = true
		a.m.captureRound()
	}
	for round := 0; round < 13; round++ {
		for i := 0; i < captureRoundMost+1; i++ {
			got := ask()
			want := i < captureRoundMost && round < captureMatchMost/captureRoundMost
			if got.Requested != want || got.Unavailable {
				t.Fatalf("round %d, capture %d: %+v, want requested %v", round, i+1, got, want)
			}
		}
		newRound()
	}
	if n := len(a.m.top.capture.queue); n != captureMatchMost {
		t.Fatalf("%d captures queued, want %d", n, captureMatchMost)
	}
}

// Three captures asked in one tick, with the Play of the Game's cut and a Top 5 cut due on the same tick, are cut one a tick:
// never two highlight cuts in a tick and none on the Play of the Game's tick. The time of one capture cut is logged (go test -v).
func TestCaptureCutsGoOneATick(t *testing.T) {
	t.Parallel()
	a, ps, codec := highlightBench(t, 3)
	const kill = 0x0830000000000003
	a.m.takeOrder(potgOrder(ps[0].body, kill, 100))
	a.m.takeOrder(potgOrder(ps[1].body, kill, 50))
	a.run(float64(potgLead) * reel.TickSeconds) // up to the tick before both cuts are due
	for i, p := range ps {
		a.m.RequestHighlight(p, captureRequest(t, codec, int32(i+1), p.entity))
	}
	cutAt := map[int]string{}
	var potgAt int
	step := a.onTick
	a.onTick = func() {
		before := a.m.top.cutTick
		step()
		if a.m.potg.reel != nil && potgAt == 0 {
			potgAt = a.m.top.potgCutTick
		}
		if tick := a.m.top.cutTick; tick != before {
			if who, ok := cutAt[tick]; ok {
				t.Fatalf("two highlight cuts at tick %d (%s and another)", tick, who)
			}
			cutAt[tick] = "a highlight"
		}
	}
	a.run(0.5)
	for _, p := range ps {
		if n := len(sentOf(a, p, reel.HighlightID)); n != 1 {
			t.Fatalf("%s: %d captures sent, want 1", p.Name(), n)
		}
	}
	if _, ok := cutAt[potgAt]; ok || potgAt == 0 {
		t.Fatalf("a highlight was cut on the Play of the Game's tick %d (cuts %v)", potgAt, cutAt)
	}
	if len(cutAt) != 4 { // ps[1]'s Top 5 play and three captures; ps[0]'s Top 5 holds the Play of the Game's cut
		t.Fatalf("%d highlight cuts, want 4: %v", len(cutAt), cutAt)
	}
}
