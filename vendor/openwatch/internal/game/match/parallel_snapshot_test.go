// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"hash/fnv"
	goruntime "runtime"
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/world"
	"openwatch/internal/testutil"
)

// OW174_PARALLEL_SNAPSHOT (on unless off) takes the other players' body snapshots and builds their frames of different bodies side by
// side (observers.Observers.Parallel), and every game gets the bytes it gets without: two Deathmatch matches of eight players on four heroes and one seed, the switch
// off in one and on in the other, send each player the same updates tick by tick, and cut the same kill cams (the killer's own body frames are in them: ownReel),
// through the countdowns, fire, deaths, respawns and a hero swap, each client acknowledging a round trip late with a datagram in seven
// lost.
func TestParallelSnapshotSendsTheSameBytes(t *testing.T) {
	// not t.Parallel: observers.LateForTest is the process's while it is set, and a parallel test starts only once every other is done
	codec, err := messages.Load(testutil.DataDir(t)) // the bench has none, so combat cuts no kill cam: the test cuts them
	if err != nil {
		t.Skip(err)
	}
	serial, sChunks, sCams, _, _ := parallelFrames(t, codec, "off")
	// a third of the bodies risky, as a state that reaches past its body makes one: they are built after the threads. These
	// bodies read nothing of another's, so the
	// whose graph evaluates an Anim alias, Soldier's 0x254) reads what the loop would have left: a match to reach one plays
	// minutes longer.
	observers.LateForTest = func(entity uint32) bool { return entity%3 == 0 }
	t.Cleanup(func() { observers.LateForTest = nil })
	parallel, pChunks, pCams, spread, late := parallelFrames(t, codec, "on")
	observers.LateForTest = nil
	if goruntime.GOMAXPROCS(0) < 2 {
		t.Skip("one thread: nothing to spread over")
	}
	// the threads are shared by every match of the process (observers.takeHelper), so a busy run of the tests may spread fewer
	if spread == 0 {
		t.Fatal("the match with the switch on spread no tick over threads: the test runs no parallel tick")
	}
	t.Logf("%d ticks, %d body chunks, %d kill cams; %d ticks spread over threads, %d of them with a risky body built after", len(serial),
		sChunks, sCams, spread, late)
	if late == 0 {
		t.Fatal("no spread tick had a risky body: the test runs no body built after the threads")
	}
	if sChunks < 1000 || sCams < 4 {
		t.Fatalf("the serial match sent %d body chunks and cut %d kill cams: the test runs no frames", sChunks, sCams)
	}
	if len(serial) != len(parallel) || sChunks != pChunks || sCams != pCams {
		t.Fatalf("%d ticks, %d chunks and %d kill cams with the switch off, %d, %d and %d on", len(serial), sChunks, sCams, len(parallel),
			pChunks, pCams)
	}
	for i := range serial {
		if serial[i] != parallel[i] {
			t.Fatalf("tick %d of %d: the games were sent other bytes with the switch on (%s, off %s)", i, len(serial), parallel[i], serial[i])
		}
	}
}

// parallelFrames plays the test's match and answers what each tick queued for every player and cut for a kill cam, how many
// statescript chunks went, how many kill cams were cut, how many ticks the observers spread over threads and in how many of them a
// risky body was built after the threads.
func parallelFrames(t *testing.T, codec *messages.Codec, parallel string) (ticks []string, chunks, cams, spread, late int) {
	const n = 8
	game, ok := testDeps(t).Maps.Find(guidname.MapTempleOfAnubis, deathmatchMode, "", true, []int{n})
	if !ok {
		t.Skip("no data for the map")
	}
	a := newBenchCard(t, game, 7, func(d *Deps) {
		d.Settings.Body = switchLookup(map[string]string{bodyscript.EnvSeed: "0x60D", bodyscript.EnvParallelSnapshot: parallel})
	})
	heroes := []uint64{strikeHero, chargeHero, tankHero, guidname.HeroTracer}
	var ps []*Player
	for i := 0; i < n; i++ {
		p := a.join(uint64(i+1), string(rune('A'+i)), 0)
		a.ackDelay(p, pingTrip, func(u *world.EntityUpdate) bool { return u.ChunkLast%7 == 3 })
		ps = append(ps, p)
	}
	read, cut := map[*Player]int{}, a.m.killCamReel(codec)
	var killer, victim *Player
	acks := a.onTick
	a.onTick = func() {
		acks()
		h := fnv.New64a()
		if killer != nil { // the tick after the kill: the reel of the killer's views
			data, id := cut(killer, victim, reel.KillCamSeconds(10))
			fmt.Fprintf(h, "kc%d %d|", id, len(data))
			h.Write(data)
			if len(data) > 0 {
				cams++
			}
			killer = nil
		}
		for _, p := range ps {
			box := a.boxes[p]
			for _, u := range box.entities[read[p]:] {
				fmt.Fprintf(h, "%d %x %d %d-%d %v %v|", p.slot, u.Entity, u.Op, u.ChunkFirst, u.ChunkLast, u.Late, u.Resend)
				if u.Chunk != nil {
					raw, _ := u.Chunk.Bytes()
					h.Write(raw)
					chunks++
				}
			}
			read[p] = len(box.entities)
		}
		ticks = append(ticks, fmt.Sprintf("%016x", h.Sum64()))
	}
	for i, p := range ps {
		a.spawn(p)
		a.pick(p, heroes[i%len(heroes)])
	}
	for i := 0; i < 90*62 && modeStage(a) < stageRound; i++ {
		a.skipIdle(ps[0], 1, stageSetup) // the assemble's and the setup's countdowns are cut short: the frames are what is tested
		a.step()
	}
	if got := modeStage(a); got != stageRound {
		t.Fatalf("stage %d, want the match (%d)", got, stageRound)
	}
	for i := 0; i < 8*62; i++ {
		for k, p := range ps {
			if k%2 == 0 && i%40 < 20 && p.hasBody { // half of them fire in bursts
				p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: 1, Subframe: commands.NoSubframe}})
			}
		}
		if i%62 == 31 {
			victim, killer = ps[(i/62)%n], ps[(i/62+1)%n]
			a.m.combat.Kill(victim, killer)
		}
		if i == 4*62 {
			a.m.SwitchHero(ps[1], strikeHero)
		}
		a.step()
	}
	o := a.m.combat.Observers()
	return ticks, chunks, cams, o.Spread, o.Late
}
