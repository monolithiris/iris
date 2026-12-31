// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bytes"
	"testing"
	"time"

	"openwatch/internal/game/messages"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/testutil"
)

// highlightBench is a Deathmatch of n players whose games' frame loops are stood in for (RemoteMovements each tick, so the
// views are recorded), with the message codec the reels encode the kill feed with.
func highlightBench(t *testing.T, n int) (*bench, []*Player, *messages.Codec) {
	t.Helper()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	a, ps := deathmatchBench(t, n, nil)
	a.m.deps.Messages = codec
	a.onTick = func() {
		for _, p := range ps {
			a.m.RemoteMovements(p)
		}
	}
	a.run(11)
	return a, ps, codec
}

// sentOf is the messages of one id a player's game was sent.
func sentOf(a *bench, p *Player, id uint32) []jamcodec.Message {
	var out []jamcodec.Message
	for _, m := range a.boxes[p].sent {
		if m.id == id {
			out = append(out, m.value)
		}
	}
	return out
}

func (h *highlightState) playFor(p *Player) *highlightPlay {
	for _, pl := range h.plays {
		if pl.player == p {
			return pl
		}
	}
	return nil
}

// Every player with a game gets one Top 5 highlight a match, of his own best play by the Play of the Game's scoring: A's later
// 80 beats his earlier 50 (each cut 2 s after it, from A's views); B's 100 is also the Play of the Game, so his card carries the
// Play of the Game bit and his reel is the Play of the Game's own cut; C, whose game is gone by the end, gets nothing. Each goes
// 25015 (the hero of the play, its score, its category, a Unix timestamp), 25014 for every player with a body (his own hero
// first), then 25010 kind 3 keyed by the 25015's UUID for a reel whose section holds that hero list and which the client's
// reader takes, 12 s long. A later better play after the send sends nothing more.
func TestEachPlayerWithAGameGetsHisOwnBestPlayOnceAsATopFiveHighlight(t *testing.T) {
	t.Parallel()
	a, ps, codec := highlightBench(t, 3)
	const kill = 0x0830000000000003
	A, B, C := ps[0], ps[1], ps[2]
	a.m.takeOrder(potgOrder(A.body, kill, 50))
	early := a.m.tick
	a.m.takeOrder(potgOrder(C.body, kill, 30))
	a.run(3)
	if pl := a.m.top.playFor(A); pl == nil || pl.reel == nil || pl.held.rec.tick != early {
		t.Fatal("A's first play was not cut 2 s after it")
	}
	a.m.takeOrder(potgOrder(B.body, kill, 50))
	a.run(0.5)
	a.m.takeOrder(potgOrder(B.body, kill, 50))
	a.run(9) // past the 8 s window: A's next play stands alone
	a.m.takeOrder(potgOrder(A.body, kill, 80))
	later := a.m.tick
	a.run(3)
	C.Attach(nil)
	a.m.overAt.Set(a.m.now)
	start, _, _ := a.m.potgWindow()
	id, made := a.m.potgMake(nodes.Order{Class: stuname.STUStatescriptActionGenerateReplayReel, Fields: map[string]expr.Value{stuname.M_desiredStartTime: start - 10}})
	if !made {
		t.Fatal("0xD94's make filed no replay")
	}
	if got := sentOf(a, A, reel.HighlightID); len(got) != 0 {
		t.Fatal("a highlight went before the Play of the Game's send")
	}
	a.m.takeOrder(nodes.Order{Class: sendReplayClass, Fields: map[string]expr.Value{stuname.M_transferType: 2, stuname.M_reelID: id}})

	bodies := 0
	for _, p := range a.m.players {
		if !p.gone && p.hasBody {
			bodies++
		}
	}
	before := uint64(time.Now().Unix()) - 60
	for _, c := range []struct {
		p     *Player
		tick  int
		score float64
		potg  bool
	}{{A, later, 80, false}, {B, a.m.potg.best.tick, 100, true}} {
		infos := sentOf(a, c.p, reel.HighlightID)
		if len(infos) != 1 {
			t.Fatalf("%s: %d highlights, want 1", c.p.Name(), len(infos))
		}
		rec := infos[0]["+0x78"].(jamcodec.Message)
		words := rec["+0x0"].(jamcodec.Message)["+0x0"].([]any)
		uuid := [2]uint64{words[0].(uint64), words[1].(uint64)}
		who := rec["+0x74"].(jamcodec.Message)["+0x0"]
		if rec["+0x10"] != c.p.heroGUID() || who != uint64(c.p.entity) || rec["+0x7C"] != c.score || rec["+0x40"] != uint64(kill) ||
			rec["+0x90"] != c.p.Name() || (rec["+0x8C"] == true) != c.potg || rec["+0x8E"] == true {
			t.Fatalf("%s: 25015 %v", c.p.Name(), rec)
		}
		if stamp := rec["+0x48"].(uint64); stamp < before || stamp > before+86400 {
			t.Fatalf("%s: timestamp %d, want about now in Unix seconds (the client prunes one a day off)", c.p.Name(), stamp)
		}
		heroes := sentOf(a, c.p, reel.HighlightHeroID)
		if len(heroes) != bodies {
			t.Fatalf("%s: %d 25014, want one for each of %d bodies", c.p.Name(), len(heroes), bodies)
		}
		for i, h := range heroes {
			key := h["+0x78"].(jamcodec.Message)["+0x0"].([]any)
			if key[0] != uuid[0] || key[1] != uuid[1] || (i == 0 && h["+0x88"].(jamcodec.Message)["+0x0"] != c.p.heroGUID()) {
				t.Fatalf("%s: 25014 %d %v", c.p.Name(), i, h)
			}
		}
		var announced jamcodec.Message
		for _, m := range sentOf(a, c.p, reel.AnnouncementID) {
			if m["+0x94"] == int64(reel.KindHighlight) {
				announced = m
			}
		}
		key := announced["+0x78"].(jamcodec.Message)["+0x0"].([]any)
		if key[0] != uuid[0] || key[1] != uuid[1] {
			t.Fatalf("%s: the kind 3 transfer's key %v is not the 25015's UUID %X", c.p.Name(), key, uuid)
		}
		pl := a.m.top.playFor(c.p)
		if pl.held.rec.tick != c.tick {
			t.Fatalf("%s: the highlight is of tick %d, want %d", c.p.Name(), pl.held.rec.tick, c.tick)
		}
		file, err := reel.WithHeroes(pl.reel, pl.heroes)
		if err != nil || announced["+0x90"] != uint64(len(file)) {
			t.Fatalf("%s: 25010 announces %v bytes, the file is %d (%v)", c.p.Name(), announced["+0x90"], len(file), err)
		}
		if listed, err := reel.Heroes(file); err != nil || len(listed) != bodies || listed[0].Hero != c.p.heroGUID() {
			t.Fatalf("%s: the reel's section lists %v (%v)", c.p.Name(), listed, err)
		}
		r, err := servertest.ReadReelWith(pl.reel, codec)
		if err != nil {
			t.Fatalf("%s: the client's reader refuses the reel: %v", c.p.Name(), err)
		}
		if r.LengthMS < 11500 || r.LengthMS > 12100 || r.LastTick != uint64(c.tick+potgLead) {
			t.Fatalf("%s: a reel of %d ms ending at tick %d, want 12 s ending 2 s after tick %d", c.p.Name(), r.LengthMS, r.LastTick, c.tick)
		}
	}
	if pl := a.m.top.playFor(B); &pl.reel[0] != &a.m.potg.reel[0] {
		t.Error("B's highlight was cut again instead of holding the Play of the Game's cut of the same play")
	}
	if got := sentOf(a, C, reel.HighlightID); len(got) != 0 {
		t.Fatalf("C, without a game, was sent %d highlights", len(got))
	}
	a.m.takeOrder(potgOrder(A.body, kill, 500))
	a.run(3)
	if got := sentOf(a, A, reel.HighlightID); len(got) != 1 {
		t.Fatalf("A has %d highlights after a better play past the send, want 1", len(got))
	}
}

// Four players score in one tick, the first also the match's best: their cuts all fall due together, but at most one
// highlight is cut a tick and none on the tick the Play of the Game is cut (whose play's highlight holds the Play of the Game's
// bytes), each from its own player's views. A mode whose end never sends the Play of the Game still sends the highlights
// highlightWait after its game over. The cuts' cost and the bytes held are logged (go test -v).
func TestHighlightCutsNeverShareATick(t *testing.T) {
	t.Parallel()
	a, ps, _ := highlightBench(t, 4)
	const kill = 0x0830000000000003
	for i, p := range ps {
		a.m.takeOrder(potgOrder(p.body, kill, float64(100-i)))
	}
	cutAt := map[*Player]int{}
	var potgAt int
	var spent time.Duration
	step := a.onTick
	a.onTick = func() {
		began := time.Now()
		step()
		spent += time.Since(began)
		for _, p := range ps {
			if pl := a.m.top.playFor(p); pl != nil && pl.reel != nil && cutAt[p] == 0 {
				cutAt[p] = a.m.tick
			}
		}
		if potgAt == 0 && a.m.potg.reel != nil {
			potgAt = a.m.tick
		}
	}
	a.run(3)
	ticks := map[int]*Player{}
	held := 0
	for _, p := range ps {
		at := cutAt[p]
		if at == 0 {
			t.Fatalf("%s's play was never cut", p.Name())
		}
		pl := a.m.top.playFor(p)
		if p == ps[0] {
			if &pl.reel[0] != &a.m.potg.reel[0] {
				t.Fatal("the match's best play was cut twice")
			}
			continue
		}
		held += len(pl.reel)
		if at == potgAt {
			t.Fatalf("%s's highlight was cut on the Play of the Game's tick %d", p.Name(), at)
		}
		if other, ok := ticks[at]; ok {
			t.Fatalf("%s's and %s's highlights were both cut at tick %d", p.Name(), other.Name(), at)
		}
		ticks[at] = p
	}
	t.Logf("cuts at ticks %v of %v (the Play of the Game's at %d); %d bytes held by %d own cuts; %v of frame loops over %d ticks",
		[]int{cutAt[ps[0]], cutAt[ps[1]], cutAt[ps[2]], cutAt[ps[3]]}, []string{ps[0].Name(), ps[1].Name(), ps[2].Name(), ps[3].Name()}, potgAt, held, len(ticks), spent, 3*1000/16)
	a.m.overAt.Set(a.m.now)
	a.run(1)
	if got := sentOf(a, ps[1], reel.HighlightID); len(got) != 0 {
		t.Fatal("the highlights went before the Play of the Game had its time")
	}
	a.run(highlightWait)
	for _, p := range ps {
		if got := sentOf(a, p, reel.HighlightID); len(got) != 1 {
			t.Fatalf("%s: %d highlights %v after the game over with no Play of the Game sent, want 1", p.Name(), len(got), highlightWait)
		}
	}
}

// The seam for Recently Captured: a finished reel goes to the player as a capture, 25015 with +0x8E set, 25014 for every player
// with a body, and the reel as a kind 3 transfer keyed by that 25015's UUID; a player without a game is refused.
func TestACaptureGoesAsAManualHighlight(t *testing.T) {
	t.Parallel()
	a, ps, codec := highlightBench(t, 2)
	data, err := a.m.KillCam(ps[0], ps[0].body, 5, codec)
	if err != nil || len(data) == 0 {
		t.Fatalf("no reel to capture: %v", err)
	}
	if err := a.m.sendCapture(ps[0], data, nil, [2]uint64{}); err != nil {
		t.Fatal(err)
	}
	infos := sentOf(a, ps[0], reel.HighlightID)
	if len(infos) != 1 || infos[0]["+0x78"].(jamcodec.Message)["+0x8E"] != true {
		t.Fatalf("capture 25015 %v", infos)
	}
	if got := sentOf(a, ps[0], reel.HighlightHeroID); len(got) != 2 {
		t.Fatalf("%d 25014, want 2", len(got))
	}
	uuid := infos[0]["+0x78"].(jamcodec.Message)["+0x0"].(jamcodec.Message)["+0x0"].([]any)
	var found bool
	for _, m := range sentOf(a, ps[0], reel.AnnouncementID) {
		key := m["+0x78"].(jamcodec.Message)["+0x0"].([]any)
		found = found || m["+0x94"] == int64(reel.KindHighlight) && key[0] == uuid[0] && key[1] == uuid[1]
	}
	if !found {
		t.Fatal("no kind 3 transfer keyed by the capture's UUID")
	}
	ps[1].Attach(nil)
	if err := a.m.sendCapture(ps[1], data, nil, [2]uint64{}); err == nil {
		t.Fatal("a capture went to a player without a game")
	}
	if !bytes.Equal(data[:3], []byte("prp")) {
		t.Fatal("the captured reel was changed")
	}
}
