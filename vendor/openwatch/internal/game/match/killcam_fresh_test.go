// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"maps"
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
	"openwatch/internal/testutil"
)

// TestAKillCamDestroysWhatItCreatesFirst: the kill cam combat sends (killCamReel) begins with a snapshot that destroys every
// entity the reel creates, reel.ClearLead ticks before the frame that creates them, unless OW174_KILLCAM_FRESH is off.
// Fail-without (local game 2026-11-29, Dorado Escort, saved live reels): a kill cam that came while the previous one still
// played (the respawn cut it) left that reel's entities in the replay world, and the next reel's create of an id it still held
// failed; the client showed the map with no view and left (:
// any record error but 0x40137 goes to the error leave), 3 rows of 3; with the destroys first, none left.
func TestAKillCamDestroysWhatItCreatesFirst(t *testing.T) {
	t.Parallel()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	a, ps := deathmatchBench(t, 2, nil)
	a.onTick = func() {
		for _, p := range ps {
			a.m.RemoteMovements(p)
		}
	}
	a.run(8)
	killer, victim := ps[0], ps[1]
	a.m.combat.Kill(victim, killer)
	a.run(0.2)
	cut := a.m.killCamReel(codec)
	data, _ := cut(killer, victim, reel.KillCamSeconds(10))
	r, err := servertest.ReadReelWith(data, codec)
	if err != nil || len(r.Frames) < 2 {
		t.Fatalf("reel: %v", err)
	}
	first, next := r.Frames[0], r.Frames[1]
	created, destroyed := map[uint32]bool{}, map[uint32]bool{}
	for _, f := range r.Frames[1:] {
		for _, e := range f.Records {
			if e.Create != nil {
				created[e.Entity] = true
			}
		}
	}
	for _, e := range first.Records {
		if e.Op == world.OpDestroy {
			destroyed[e.Entity] = true
		}
	}
	if len(created) == 0 || len(first.Records) != len(destroyed) || !maps.Equal(created, destroyed) {
		t.Fatalf("the first frame: %d records, %d destroys; the reel creates %d entities", len(first.Records), len(destroyed), len(created))
	}
	if !first.Snapshot || next.Snapshot || next.Tick != first.Tick+reel.ClearLead || r.FirstTick != uint64(first.Tick) {
		t.Fatalf("first frame tick %d snapshot %v, next tick %d snapshot %v, section from tick %d", first.Tick, first.Snapshot, next.Tick, next.Snapshot, r.FirstTick)
	}
	setSwitches(a, map[string]string{bodyscript.EnvKillCamFresh: "off"})
	data, _ = cut(killer, victim, reel.KillCamSeconds(10))
	if r, err = servertest.ReadReelWith(data, codec); err != nil || len(r.Frames[0].Records) == 0 || r.Frames[0].Records[0].Create == nil {
		t.Fatalf("switch off: the first frame creates nothing (%v)", err)
	}
}

// creatingFrames are a kill cam's frames from the one that creates its entities: without the first when it only destroys
// (reel.ClearFirst).
func creatingFrames(r *servertest.Reel) []servertest.ReelFrame {
	for _, e := range r.Frames[0].Records {
		if e.Op != world.OpDestroy {
			return r.Frames
		}
	}
	return r.Frames[1:]
}
