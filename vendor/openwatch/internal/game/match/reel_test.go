// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"openwatch/internal/bits"
	"openwatch/internal/game/messages"
	"openwatch/internal/testutil"

	"openwatch/internal/game/reel"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
)

// reelGolden is the reel this test writes for the client's parser test (OpenWatchClient crates/ow-net/testdata/reel_practice.prp,
// copied by hand): regenerated with OW_UPDATE_GOLDEN=1.
const reelGolden = "../reel/testdata/practice.prp"

// TestAViewersRecordsMakeAReelTheClientReads: a headless practice match with one player; what the player's game was queued
// per tick goes into a reel.Recorder, the window from the join becomes a reel file (reel.Write), and the reel reads back as the
// client's reader takes it (servertest.ReadReel): a first snapshot that creates entities, frames in tick order, every create and
// update record parsed to its exact length with its component bytes aligned to the frame payload.
func TestAViewersRecordsMakeAReelTheClientReads(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	p := a.join(1, "A", 1)
	box := a.boxes[p]
	acked := 0
	a.onTick = func() { // the game acknowledges every Statescript chunk, so the streams keep sending
		for ; acked < len(box.entities); acked++ {
			if u := box.entities[acked]; u.Stream != nil {
				if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
					s.Arrived(u.ChunkLast)
				}
			}
		}
	}
	a.spawn(p)
	for _, h := range a.m.deps.Spawnable.All() {
		if h.Name == "Tracer" {
			a.pick(p, h.GUID)
		}
	}
	a.run(2)
	rec := reel.NewRecorder[*world.EntityUpdate](1 << 20)
	for i, item := range box.entities {
		rec.Add(1, box.ticks[i], item)
	}
	ticks, records := rec.Window(1, 0, a.tick)
	if len(ticks) < 10 {
		t.Fatalf("%d ticks recorded", len(ticks))
	}
	frames := make([]reel.Frame, len(ticks))
	for i := range ticks {
		frames[i] = reel.Frame{Tick: uint32(ticks[i]), Records: records[i]}
	}
	w := reel.World{Map: a.m.maps.MapGUID, Mode: a.m.maps.ModeGUID, Quanta: 16}
	data, err := reel.Write(w, frames)
	if err != nil {
		t.Fatal(err)
	}
	got, err := servertest.ReadReel(data)
	if err != nil {
		t.Fatal(err)
	}
	if got.Map != w.Map || got.Mode != w.Mode || got.Quanta != 16 || got.FirstTick != uint64(ticks[0]) || got.LastTick != uint64(a.tick) && got.LastTick != uint64(ticks[len(ticks)-1]) {
		t.Errorf("the header: %+v", got)
	}
	if len(got.Frames) != len(frames) || !got.Frames[0].Snapshot || got.Frames[1].Snapshot {
		t.Fatalf("%d frames of %d, snapshot flags %v %v", len(got.Frames), len(frames), got.Frames[0].Snapshot, got.Frames[1].Snapshot)
	}
	creates, updates, moved, chunks := 0, 0, 0, 0
	for _, f := range got.Frames {
		for _, e := range f.Records {
			switch {
			case e.Create != nil:
				creates++
			case e.Update != nil:
				updates++
			}
			if e.Movement != nil {
				moved++
			}
			if e.Chunk != nil {
				chunks++
			}
		}
	}
	if creates == 0 || chunks == 0 { // movement goes out of the frame loop, not QueueEntities: see docs/DESIGN.md "Replays"
		t.Errorf("creates %d, updates %d, movement records %d, chunks %d", creates, updates, moved, chunks)
	}
	t.Logf("%d frames, %d bytes: creates %d, updates %d, movement %d, chunks %d", len(got.Frames), len(data), creates, updates, moved, chunks)
	if os.Getenv("OW_UPDATE_GOLDEN") != "" {
		if err := os.MkdirAll(filepath.Dir(reelGolden), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(reelGolden, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if golden, err := os.ReadFile(reelGolden); err == nil {
		if _, err := servertest.ReadReel(golden); err != nil {
			t.Errorf("the golden reel: %v", err)
		}
	}
}

// killCamGolden and killCamPieces are the kill cam this test writes for the client's playback test (OpenWatchClient
// crates/ow-net/testdata/reel_killcam.prp and .pieces, copied by hand): the reel and its transfer's raw piece bodies back to
// back (each `u16 transfer, u16 index, u16 length, bytes`), regenerated with OW_UPDATE_GOLDEN=1.
const (
	killCamGolden = "../reel/testdata/killcam.prp"
	killCamPieces = "../reel/testdata/killcam.pieces"
)

// TestAKillCamIsTheKillersViewFromASnapshot: a two-player Deathmatch, every game's frame loop stood in for (RemoteMovements each
// tick, so the bodies' movement is recorded); A kills B and the kill cam of the killer's last seconds is cut (Match.KillCam). The
// reel reads back as the client takes it: its first frame is a snapshot that creates both bodies (they were created long before
// the window), later frames carry both bodies' movement (the killer's own included, which its game is never sent), and the
// killer's record carries the ELIMINATED notice (25005) in channel 0's entity part.
func TestAKillCamIsTheKillersViewFromASnapshot(t *testing.T) {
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
	a.run(8) // the bodies come at the round's start: past the kill cam's window, so only the snapshot can create them
	killer, victim := ps[0], ps[1]
	a.m.combat.Kill(victim, killer)
	a.run(0.2)
	seconds := reel.KillCamSeconds(10)
	data, err := a.m.KillCam(killer, killer.body, seconds, codec)
	if err != nil || len(data) == 0 {
		t.Fatalf("no kill cam: %d bytes, %v", len(data), err)
	}
	got, err := servertest.ReadReelWith(data, codec)
	if err != nil {
		t.Fatal(err)
	}
	if want := uint64(a.tick); got.LastTick != want {
		t.Errorf("last tick %d, want %d", got.LastTick, want)
	}
	if span := int(got.LastTick - got.FirstTick); span < int(seconds/reel.TickSeconds)-2 {
		t.Errorf("the reel spans %d ticks, want about %v s", span, seconds)
	}
	created := map[uint32]bool{}
	for _, e := range got.Frames[0].Records {
		if e.Create != nil {
			created[e.Entity] = true
		}
	}
	if !created[killer.body] || !created[victim.body] {
		t.Errorf("the snapshot creates %d entities, the killer's body %v, the victim's %v", len(created), created[killer.body], created[victim.body])
	}
	// The viewer's owner streams stay out (a replay world cannot play owner packets, 17.1); its own body comes as any other
	// client sees it (observers.OwnReeler): the snapshot's full H = 0 frame (first 0), then deltas that follow on (first <=
	// the last applied + 1). Fail-without (2f8c4b7e): no chunk of the killer's body at all, so the replay drew the hero with
	// no weapon and in the default pose (live 2026-11-01).
	ownLast := -1
	for _, f := range got.Frames {
		for _, e := range f.Records {
			if e.Chunk == nil {
				continue
			}
			if e.Entity == killer.entity {
				t.Fatalf("frame %d: an owner chunk of %08X in the reel", f.Number, e.Entity)
			}
			if e.Entity != killer.body {
				continue
			}
			switch {
			case ownLast < 0 && (f.Number != got.Frames[0].Number || e.Chunk.First != 0):
				t.Fatalf("frame %d: the killer's body's first chunk starts at %d, want the snapshot's full frame", f.Number, e.Chunk.First)
			case ownLast >= 0 && (e.Chunk.First > ownLast+1 || e.Chunk.Last() <= ownLast):
				t.Fatalf("frame %d: the killer's body's chunk %d..%d does not follow %d", f.Number, e.Chunk.First, e.Chunk.Last(), ownLast)
			}
			ownLast = e.Chunk.Last()
		}
	}
	if ownLast < 0 {
		t.Errorf("no statescript chunk of the killer's own body in the reel: the replay shows its hero without weapon or pose")
	}
	moved := map[uint32]int{}
	var notices []uint32
	for _, f := range got.Frames[1:] {
		for _, e := range f.Records {
			if e.Movement != nil {
				moved[e.Entity]++
			}
			for _, m := range e.Messages {
				if e.Entity != killer.body && e.Entity != killer.entity {
					t.Errorf("message %d in %08X's record, not the viewpoint's", m.ID, e.Entity)
				}
				notices = append(notices, m.ID)
			}
		}
	}
	if moved[killer.body] < len(got.Frames)/2 || moved[victim.body] == 0 {
		t.Errorf("movement records: the killer's body %d, the victim's %d, of %d frames", moved[killer.body], moved[victim.body], len(got.Frames))
	}
	if !slices.Contains(notices, 25005) {
		t.Errorf("the kill feed in the reel: %v, want 25005", notices)
	}
	t.Logf("%d frames, %d bytes, snapshot creates %d, notices %v", len(got.Frames), len(data), len(created), notices)
	if os.Getenv("OW_UPDATE_GOLDEN") != "" {
		bodies, err := reel.Split(1, data)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(killCamGolden, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(killCamPieces, slices.Concat(bodies...), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestTheMatchMakesKillCamReelsWithCountingIDs: combat.Config.KillCamReel as the match sets it (killCamReel): the killer's
// views with the killer's body as the view, a reel the client reads, replay ids 1, 2...; no codec, no kill cam.
func TestTheMatchMakesKillCamReelsWithCountingIDs(t *testing.T) {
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
	if a.m.killCamReel(nil) != nil {
		t.Fatal("a kill cam without a codec")
	}
	make := a.m.killCamReel(codec)
	for want := int32(1); want <= 2; want++ {
		data, id := make(killer, victim, reel.KillCamSeconds(10))
		if len(data) == 0 || id != want {
			t.Fatalf("reel of %d bytes, id %d; want id %d", len(data), id, want)
		}
		if _, err := servertest.ReadReelWith(data, codec); err != nil {
			t.Fatalf("the client reader refuses it: %v", err)
		}
	}
}

// TestAReelHoldsNoOwnerChunks: the reel tap keeps the viewer's owner streams' chunks (player entity, own body, game mode entity)
// out of the reel and leaves every other record as it was queued (fail-without: the owner chunks go into the kill cam).
func TestAReelHoldsNoOwnerChunks(t *testing.T) {
	t.Parallel()
	p := &Player{entity: 0x80001000, body: 0x00001040}
	chunk := func(e uint32, op int) *world.EntityUpdate {
		u := world.NewEntityUpdate(e)
		u.Chunk, u.ChunkLast, u.Op = &bits.Writer{}, 3, op
		return u
	}
	in := []*world.EntityUpdate{chunk(0x00001050, 0), chunk(p.entity, 0), chunk(p.body, world.OpUpdate), chunk(GameModeEntity, 0)}
	got := p.reelRecords(in)
	if len(got) != len(in) || got[0] != in[0] || got[0].Chunk == nil {
		t.Fatalf("another entity's chunk: %+v", got)
	}
	// the graph's frames of the mode entity are remote frames, numbered from its full frame on: they stay
	p2 := &Player{entity: p.entity, body: p.body, modeRemote: &modeRemote{first: 3}}
	if kept := p2.reelRecords([]*world.EntityUpdate{chunk(GameModeEntity, 0)}); kept[0].Chunk == nil {
		t.Error("the graph's chunk of the mode entity left out of the reel")
	}
	p2.modeRemote.first = 4
	if kept := p2.reelRecords([]*world.EntityUpdate{chunk(GameModeEntity, 0)}); kept[0].Chunk != nil {
		t.Error("a hand-written chunk of the mode entity in the reel")
	}
	for i, u := range got[1:] {
		if u.Chunk != nil || u.Stream != nil || u.Entity != in[i+1].Entity || u.Op != in[i+1].Op {
			t.Errorf("record %d: %+v, want the update without its chunk", i+1, u)
		}
		if in[i+1].Chunk == nil {
			t.Errorf("record %d: the queued update lost its chunk", i+1)
		}
	}
}

// TestABotsKillCamIsTheVictimsViews: a killer without a game (a bot: no outbox, so its slot records no views) still gives the
// victim a kill cam, cut from the victim's own views and seen from the killer's body (fail-without: an empty reel, no kill cam
// sent; live hl1 2026-10-31, tools/autotest/hl1_killcam.txt).
func TestABotsKillCamIsTheVictimsViews(t *testing.T) {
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
	killer.Attach(nil) // as a bot: no game, no views
	a.m.reels.Forget(killer.reelKey())
	data, id := a.m.killCamReel(codec)(killer, victim, reel.KillCamSeconds(10))
	if len(data) == 0 || id != 1 {
		t.Fatalf("reel of %d bytes, id %d: no kill cam for a bot's victim", len(data), id)
	}
	if _, err := servertest.ReadReelWith(data, codec); err != nil {
		t.Fatalf("the client reader refuses it: %v", err)
	}
}

// TestAKillCamNoGameCanPlayIsCountedButNotCut: a player's kill of a victim with no game (a bot) cuts no reel and dumps no
// inputs, yet takes the next replay id and passes combat's send as a cut reel did, so the ids of the kill cams after it stay
// (fail-without: the killer's views cut and dumped for nobody, 425-610 KB on the tick, live 2026-11-28). A player victim
// still gets its reel; a window with no records is cut as before (no reel, the id counted).
func TestAKillCamNoGameCanPlayIsCountedButNotCut(t *testing.T) {
	t.Setenv("OW174_INPUT_RECORD", "on") // TestMain turns it off: the dump is what is watched
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	a, ps := deathmatchBench(t, 3, func(d *Deps) { d.InputsDir = t.TempDir() })
	t.Cleanup(a.m.inputs.close)
	a.onTick = func() {
		for _, p := range ps {
			a.m.RemoteMovements(p)
		}
	}
	a.run(8)
	killer, bot, player := ps[0], ps[1], ps[2]
	bot.Attach(nil) // no game, as a bot
	cut := a.m.killCamReel(codec)
	dumped := a.m.historyWritten
	data, id := cut(killer, bot, reel.KillCamSeconds(10))
	if !slices.Equal(data, unplayedReel) || id != 1 || a.m.historyWritten != dumped {
		t.Fatalf("bot victim: %d bytes, id %d, dumped %v; want the stand-in, id 1, no dump", len(data), id, a.m.historyWritten != dumped)
	}
	if _, err := reel.SendKillCam(bot, a.m.combat.ReelIDs(), id, reel.Viewpoint{Killer: killer.entity, Name: killer.name}, data); err != nil {
		t.Fatalf("combat's send refuses the stand-in: %v", err)
	}
	data, id = cut(killer, player, reel.KillCamSeconds(10))
	if id != 2 || a.m.historyWritten == dumped {
		t.Fatalf("player victim: id %d, dumped %v; want id 2 and the dump", id, a.m.historyWritten != dumped)
	}
	<-a.m.historyWritten
	if _, err := servertest.ReadReelWith(data, codec); err != nil {
		t.Fatalf("player victim: the client reader refuses its reel: %v", err)
	}
	killer.Attach(nil) // the views are the bot's, and none are kept
	a.m.reels.Forget(killer.reelKey())
	a.m.reels.Forget(bot.reelKey())
	if data, id := cut(killer, bot, reel.KillCamSeconds(10)); len(data) != 0 || id != 3 {
		t.Fatalf("no records: %d bytes, id %d; want none, id 3", len(data), id)
	}
}

// A player who leaves right after a kill cam leaves its reel in the logs, as it was sent, to play again on a game here (a
// live drop after a kill cam is the client's error leave, whose code the server is not sent); a later leave keeps nothing.
func TestALeaveRightAfterAKillCamSavesItsReel(t *testing.T) {
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	a, ps := deathmatchBench(t, 3, func(d *Deps) { d.InputsDir = dir })
	a.onTick = func() {
		for _, p := range ps {
			a.m.RemoteMovements(p)
		}
	}
	a.run(8)
	killer, early, late := ps[0], ps[1], ps[2]
	cut := a.m.killCamReel(codec)
	sent, id := cut(killer, early, reel.KillCamSeconds(10))
	if len(sent) == 0 {
		t.Fatal("no kill cam was cut")
	}
	if late, _ := cut(killer, late, reel.KillCamSeconds(10)); len(late) == 0 {
		t.Fatal("no second kill cam was cut")
	}
	a.run(2)
	a.m.Leave(early, "left")
	past := leaveReelSeconds / reel.TickSeconds
	a.m.tick += int(past) + 1
	a.m.Leave(late, "left")
	path := filepath.Join(dir, fmt.Sprintf("%s-killcam-leave-%08X-%d.prp", a.m.recordingName(), early.entity, id))
	var saved []byte
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if saved, err = os.ReadFile(path); err == nil || time.Now().After(deadline) {
			break
		}
	}
	if !bytes.Equal(saved, sent) {
		t.Fatalf("the early leaver's reel: %d bytes saved (%v), %d sent", len(saved), err, len(sent))
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "*-killcam-leave-*")); len(files) != 1 {
		t.Errorf("reels saved: %v; want only the early leaver's", files)
	}
}

// TestAKillCamSnapshotLinksTheKillersPlayerToItsBody: the replay player follows the viewpoint through the named entity's
// possession, so the reel's first frame must give the killer's player entity
// (25011's entity, the reel's view) its component 44 naming the killer's body, though the victim's client was told it as an
// update long before the window (showPossession). Catches: the snapshot built only the creates (the player entity's create
// carries 26/29/74, no 44), so the replay camera followed no body (live hl5: an orange close-up for kill cam and POTG).
func TestAKillCamSnapshotLinksTheKillersPlayerToItsBody(t *testing.T) {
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
	a.run(8) // the possession goes out at the bodies' first ticks: past the window
	killer, victim := ps[0], ps[1]
	killer.Attach(nil) // as a bot: the victim's views
	a.m.reels.Forget(killer.reelKey())
	data, _ := a.m.killCamReel(codec)(killer, victim, reel.KillCamSeconds(10))
	r, err := servertest.ReadReelWith(data, codec)
	if err != nil || len(r.Frames) == 0 {
		t.Fatalf("reel: %v", err)
	}
	created, linked := false, false
	for _, e := range creatingFrames(r)[0].Records {
		if e.Entity != killer.entity {
			continue
		}
		if e.Create != nil {
			created = true
		}
		var comps servertest.Components
		if e.Create != nil {
			comps = e.Create.Components
		} else if e.Op == world.OpUpdate {
			comps = e.Update
		}
		if c44, ok := comps[44]; ok && created {
			for _, v := range c44 {
				if v == uint64(killer.body) {
					linked = true
				}
			}
		}
	}
	if !created || !linked {
		t.Fatalf("snapshot: killer's player %08X created %v, its 44 names body %08X %v", killer.entity, created, killer.body, linked)
	}
}

// TestAKillCamsBodyCreatesComeBeforeTheWindowsMovement: the replay world's body takes a movement record into component 0x1C's
// ring A only when the record's frame is above the newest entry's, and the create's movement block is that first entry
// , so every body the reel's snapshot creates must carry a movement frame
// below the window's first movement record of it, and the viewpoint's body (the killer's, through its player's 44) must get
// records. Catches: the creates were built at the cut (their Build reads the match's tick then), so their frame was the
// window's last tick and the replay ignored every record of the window (live hl5/hl6: an orange close-up for kill cam and POTG).
func TestAKillCamsBodyCreatesComeBeforeTheWindowsMovement(t *testing.T) {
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
	killer.Attach(nil) // as a bot: the victim's views
	a.m.reels.Forget(killer.reelKey())
	data, _ := a.m.killCamReel(codec)(killer, victim, reel.KillCamSeconds(10))
	r, err := servertest.ReadReelWith(data, codec)
	if err != nil || len(r.Frames) < 2 {
		t.Fatalf("reel: %v", err)
	}
	frames := creatingFrames(r)
	createdAt := map[uint32]uint32{}
	for _, e := range frames[0].Records {
		if e.Create != nil && e.Create.Movement != nil {
			createdAt[e.Entity] = e.Create.Movement.FrameOf(uint32(world.CreateBase))
		}
	}
	if _, ok := createdAt[killer.body]; !ok {
		t.Fatalf("the snapshot creates no movement state for the killer's body %08X", killer.body)
	}
	firstRecord := map[uint32]uint32{}
	for _, f := range frames[1:] {
		for _, e := range f.Records {
			if _, seen := firstRecord[e.Entity]; e.Movement != nil && !seen {
				firstRecord[e.Entity] = e.Movement.FrameOf(f.Tick)
			}
		}
	}
	for id, at := range createdAt {
		first, ok := firstRecord[id]
		if !ok {
			continue
		}
		if at >= first {
			t.Errorf("entity %08X: its create's movement frame %d is not below its first record's %d (the replay takes no record)", id, at, first)
		}
	}
	if _, ok := firstRecord[killer.body]; !ok {
		t.Errorf("no movement record of the killer's body %08X in the window", killer.body)
	}
}
