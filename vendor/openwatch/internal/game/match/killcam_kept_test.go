// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bytes"
	"testing"

	"openwatch/internal/game/messages"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/world"
	"openwatch/internal/testutil"
)

// TestTheVictimsOfOneTickGetTheBytesOfTheirOwnCut (keptCut): one killer's victims cut in one tick get the bytes a cut of
// their own writes, and the replay ids count up one a victim. The second victim's are the first's, not written again; a
// change between two cuts of what a record's Build reads at the cut writes the third again.
func TestTheVictimsOfOneTickGetTheBytesOfTheirOwnCut(t *testing.T) {
	t.Parallel()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	a, ps := deathmatchBench(t, 4, nil)
	a.onTick = func() {
		for _, p := range ps {
			a.m.RemoteMovements(p)
		}
	}
	a.run(8)
	killer, victims := ps[0], ps[1:]
	for _, v := range victims {
		a.m.combat.Kill(v, killer)
	}
	a.run(0.2)
	// a record of the killer's view that builds from the match's state at the cut (the board's keep their tick's: queueHUDUpdate)
	slot := 1
	u := world.NewEntityUpdate(killer.entity)
	u.Op, u.Build = world.OpUpdate, func(origin int) (*world.Record, error) {
		look := a.m.participant(killer)
		look[2] = slot
		return world.Update(origin, world.Components{{Index: 74, Values: look}})
	}
	a.m.reels.Add(killer.reelKey(), a.m.tick, u)
	seconds := reel.KillCamSeconds(10)
	from := a.m.tick - int(seconds/reel.TickSeconds+0.5)
	own := func() []byte { // the victim's own cut, as killCamReel writes it under the default switches
		data, err := a.m.cutReelWith(func(w reel.World, frames []reel.Frame) ([]byte, error) {
			return reel.WriteCompressed(w, reel.ClearFirst(frames))
		}, killer, killer.entity, from, a.m.tick, codec, nil)
		if err != nil || len(data) == 0 {
			t.Fatalf("own cut: %d bytes, %v", len(data), err)
		}
		return data
	}
	cut := a.m.killCamReel(codec)
	want := own()
	first, id := cut(killer, victims[0], seconds)
	if !bytes.Equal(first, want) {
		t.Fatalf("the first victim's cam is %d bytes, its own cut %d", len(first), len(want))
	}
	want = own()
	second, next := cut(killer, victims[1], seconds)
	if !bytes.Equal(second, want) || next != id+1 {
		t.Fatalf("the second victim's cam: %d bytes, id %d; its own cut %d bytes, id %d", len(second), next, len(want), id+1)
	}
	if &second[0] != &first[0] {
		t.Error("the second victim's cam was written again")
	}
	slot = 2 // what a record builds at the cut changes
	want = own()
	if bytes.Equal(want, first) {
		t.Fatal("the change made no other cam: the test sees nothing")
	}
	third, last := cut(killer, victims[2], seconds)
	if !bytes.Equal(third, want) || last != id+2 {
		t.Fatalf("after the change: %d bytes, id %d; its own cut %d bytes, id %d", len(third), last, len(want), id+2)
	}
}

// TestAMultiKillsCamsAreCutOnce: two players killed by one in one tick are each sent the kill cam their death scripts make in
// one tick, the same bytes, and the second's is the first's (keptCut).
func TestAMultiKillsCamsAreCutOnce(t *testing.T) {
	t.Parallel()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	a, ps := deathmatchBench(t, 3, func(d *Deps) { d.Messages = codec })
	a.onTick = func() {
		for _, p := range ps {
			a.m.RemoteMovements(p)
		}
	}
	a.run(8)
	killer, v1, v2 := ps[0], ps[1], ps[2]
	if !a.m.combat.Kill(v1, killer) || !a.m.combat.Kill(v2, killer) {
		t.Fatal("the kills did not kill")
	}
	for i := 0; i < 5*62 && (v1.lastKillCam.data == nil || v2.lastKillCam.data == nil); i++ {
		a.step()
	}
	k1, k2 := v1.lastKillCam, v2.lastKillCam
	if k1.data == nil || k2.data == nil {
		t.Fatal("no kill cams")
	}
	t.Logf("kill cams %d and %d at ticks %d and %d, %d and %d bytes", k1.id, k2.id, k1.tick, k2.tick, len(k1.data), len(k2.data))
	if k1.tick != k2.tick || k2.id != k1.id+1 && k1.id != k2.id+1 || !bytes.Equal(k1.data, k2.data) {
		t.Fatal("the two cams are not one tick's cams of the same bytes under ids one apart")
	}
	if &k1.data[0] != &k2.data[0] {
		t.Error("the second cam was written again")
	}
}
