// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/messages"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/testutil"
)

// A replay holds what a live client got of a kill: fail-without each part (kc1, user: timing off, no eliminations, no critical
// hit sounds in the kill cam; "normal play is fine").
// - The reel is made at the death script's n2, min(2.5, delay - 0.5) s past the kill, so it runs on past the kill; made at the
// death it ended on the kill, and its 25005 fell in its last frame.
// - The mode entity's graph frames are in it, opening with a full frame: the replayed 25005 becomes 0xF76 to the mode's client
// graphs.
// - The notices are in the records of the viewpoint player and its body (reel.World.ViewBody).
// - The killer's own body's frames run the kill sound of 0x1C7, which no other client's view shows (OthersSee).
func TestAKillCamHoldsWhatFollowsTheKill(t *testing.T) {
	t.Parallel()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	a, ps := deathmatchBench(t, 2, func(d *Deps) { d.Messages = codec })
	acked := map[*Player]*int{}
	a.onTick = func() {
		for _, p := range ps {
			a.m.RemoteMovements(p)
			if acked[p] == nil {
				acked[p] = new(int)
			}
			ack(a.boxes[p], acked[p])
		}
	}
	a.run(8)
	killer, victim := ps[0], ps[1]
	inst := instanceOf(victim, 0x1CB)
	if inst == nil {
		t.Fatal("no death script")
	}
	if !a.m.combat.Kill(victim, killer) {
		t.Fatal("the kill did not kill")
	}
	killTick := a.tick
	if a.m.killCams != 0 {
		t.Fatal("the kill cam was made at the death")
	}
	madeTick := -1
	for i := 0; i < 8*62 && madeTick < 0; i++ {
		a.step()
		if a.m.killCams > 0 {
			madeTick = a.tick
		}
	}
	if madeTick < 0 {
		t.Fatal("no kill cam was made")
	}
	// n1's wait: 2.5 s with the bench's respawn; a tick's rounding either way, and the script's own steps
	if past := float64(madeTick-killTick) * reel.TickSeconds; past < 2.4 || past > 2.7 {
		t.Errorf("the reel is made %.2f s past the kill, want n1's 2.5", past)
	}
	if v := inst.FindVar(expr.InstanceScope, killCamIDVar, false); v == nil || expr.Int(v.Value()) != int(a.m.killCams) {
		t.Errorf("0x55E does not name the reel made: %v", v)
	}
	data, err := a.m.KillCam(killer, killer.entity, reel.KillCamSeconds(10), codec)
	if err != nil || len(data) == 0 {
		t.Fatalf("no reel: %d bytes, %v", len(data), err)
	}
	got, err := servertest.ReadReelWith(data, codec)
	if err != nil {
		t.Fatal(err)
	}
	if int(got.LastTick) != a.tick {
		t.Errorf("the reel ends at tick %d, want %d", got.LastTick, a.tick)
	}
	noticeTick, modeFull, modeChunks, modeLast := -1, false, 0, -1
	carriers := map[uint32]bool{}
	for fi, f := range got.Frames {
		for _, e := range f.Records {
			for _, m := range e.Messages {
				if m.ID == 25005 {
					noticeTick = int(f.Tick)
					carriers[e.Entity] = true
				}
			}
			if e.Entity != GameModeEntity || e.Chunk == nil {
				continue
			}
			if fi == 0 && e.Chunk.First == 0 {
				modeFull = true
			}
			if modeLast >= 0 && (e.Chunk.First > modeLast+1 || e.Chunk.Last() <= modeLast) {
				t.Errorf("frame %d: the mode entity's chunk %d..%d does not follow %d", f.Number, e.Chunk.First, e.Chunk.Last(), modeLast)
			}
			modeLast = e.Chunk.Last()
			modeChunks++
		}
	}
	if noticeTick < 0 || int(got.LastTick)-noticeTick < 140 {
		t.Errorf("25005 at tick %d of a reel ending at %d: it wants the seconds past the kill to show", noticeTick, got.LastTick)
	}
	if !carriers[killer.entity] || !carriers[killer.body] {
		t.Errorf("25005 in the records of %v, want the player %08X and its body %08X", carriers, killer.entity, killer.body)
	}
	if !modeFull {
		t.Errorf("the reel's first frame has no full frame of the mode entity (%d chunks): no 0x1FC0 in the replay world", modeChunks)
	}
	// the killer's own body as the reel holds it: the run item of 0x1C7's kill sound, an effect OthersSee refuses
	d := &decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs}
	client, err := d.BodyForHero(strikeHero)
	if err != nil {
		t.Fatal(err)
	}
	sounds := 0
	for _, f := range a.m.reels.Cut(killer.reelKey(), int(got.FirstTick), a.tick, func(reel.Said) (reel.Notice, bool) { return reel.Notice{}, false }) {
		for _, u := range f.Records {
			if u.Entity != killer.body || u.Chunk == nil {
				continue
			}
			raw, err := u.Chunk.Bytes()
			if err != nil {
				t.Fatal(err)
			}
			before := client.Applied
			frame, err := client.Apply(raw, u.Chunk.Len())
			if err != nil {
				t.Fatalf("tick %d: the killer's chunk does not read: %v", f.Tick, err)
			}
			for _, run := range frame.Runs {
				index := client.Instances[run.Instance]
				if index == 0x1C7 && (run.Frame == 0 || run.Frame > before) && int(f.Tick) >= killTick {
					sounds++
				}
			}
		}
	}
	if sounds == 0 {
		t.Error("the reel's own-body frames run nothing of 0x1C7 after the kill: no kill sound in the replay")
	}
	t.Logf("kill %d, made %d, notice %d, mode chunks %d, 0x1C7 runs %d", killTick, madeTick, noticeTick, modeChunks, sounds)
	if left := len(killer.bodyScript.Comp.UnseenPlays); left != 0 {
		t.Errorf("%d effects left for the reels after the ticks: they pile up", left)
	}
}
