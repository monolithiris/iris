// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
)

// The sound of a Control point reaching 100 % (p110_capsound; the user: "the sound when a point reaches 100%, without
// overtime"), judged on Ilios with one hero a team and team 0's hero kept on the round's point. Data (gdump EC2, E8E, B78):
// team 0's meter, ChaseVar n127 toward 100 at 0x90C, finishes, n136 -> n140 -> n139 -> n260 sends 0x87A to the round's point
// (0xEC2's #10164[#10146]); the point's n93 hands it on (n94) to its ring #1417, whose n39 -> n43 (11972 = the point's owner)
// -> n28 plays effect 0x3B1 (the capture-complete sounds, team-coloured), an RM item to every client. The view of team 0's
// client must run the ring's n28 once the meter is full and before the round's end screen. The meter's own tick n316 (effect
// 0x188A / 0x188B, an RM item of the mode entity) plays at each whole percent (n126 watches floor(0x1330)), the 100th included.
// Caught: the mode entity's component kept none of its Play-effect actions (RecordPlays was never set since the mode entity's
// driver.Wrap was lost in a merge), so no RM item of the mode graph ever reached a client: no percent tick, no 100 %.
const (
	controlModeGraph  = 0xEC2
	controlMeterTick0 = 316 // the Play effect n126 runs as team 0's meter passes a whole percent
)

func TestAControlMeterReaching100PlaysItsSounds(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	a := newBenchWith(t, game, nil)
	ps := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
	views := []*clientview.Client{viewOf(t, a, ps[0]), viewOf(t, a, ps[1])}
	for _, p := range ps {
		a.spawn(p)
		a.pick(p, chargeHero)
	}
	var stand *mapobjs.Runner
	a.onTick = func() {
		if stand != nil && ps[0].hasBody {
			at, _, _ := stand.Pose()
			ps[0].mover.Relocate(at)
		}
	}
	seen := map[*Player]int{}
	ack := func() {
		for _, p := range ps {
			box := a.boxes[p]
			for ; seen[p] < len(box.entities); seen[p]++ {
				u := box.entities[seen[p]]
				if ack, ok := u.Stream.(interface{ Arrived(int) }); ok {
					ack.Arrived(u.ChunkLast)
				}
			}
		}
	}
	const tick = 1.0 / 62
	now := 0.0
	var point *mapobjs.Runner
	var fullAt, wonAt float64
	fullTick, wonTick, hundredTick := 0, 0, 0
	for now < 400 && !a.m.Finished() && wonAt == 0 {
		a.skipIdle(ps[0], 1, stageSetup)
		a.step()
		ack()
		now += tick
		st := modeStage(a)
		if st == stageBetween {
			wonAt, wonTick = now, a.tick
			break
		}
		if st != stageRound {
			continue
		}
		if stand = activePoint(a); stand != nil {
			point = stand
		}
		if fullAt == 0 && modeNum(a, controlMeter0) >= 99 {
			fullAt, fullTick = now, a.tick
		}
		if hundredTick == 0 && modeNum(a, controlMeter0) >= 100 {
			hundredTick = a.tick
		}
	}
	if hundredTick == 0 {
		hundredTick = wonTick // the meter's last write and the round's end in one frame
	}
	if point == nil || fullAt == 0 || wonAt == 0 {
		t.Fatalf("after %.1f s: point %v, meter full at %.1f s, round won at %.1f s", now, point != nil, fullAt, wonAt)
	}
	// a few more frames for the RM items of the round's last frame to go
	for range 10 {
		a.step()
		ack()
	}
	var ring *mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if r.Instance(ringGraph) == nil {
			continue
		}
		if ring == nil || dist2(r.Position, point.Position) < dist2(ring.Position, point.Position) {
			ring = r
		}
	}
	if ring == nil {
		t.Fatal("no capture ring runs the graph 0xB78")
	}
	// the meter's tick n316 (0x188A / 0x188B by the viewer's team) for each whole percent, watched by n126 on floor(0x1330):
	// the last one, 99 -> 100, is the sound of the point reaching 100 %
	ticks := views[0].Ran(GameModeEntity, controlModeGraph, controlMeterTick0)
	t.Logf("team 0's client ran the meter's tick 0xEC2 n%d %d times; meter 100 at tick %d, round won at tick %d", controlMeterTick0, len(ticks), hundredTick, wonTick)
	at100 := 0
	for _, at := range ticks {
		if at >= hundredTick && at <= wonTick+2 {
			at100++
		}
	}
	if len(ticks) < 99 || at100 != 1 {
		t.Errorf("team 0's client ran the meter's tick (0xEC2 n%d) %d times, %d of them at the meter's 100 %% (ticks %d..%d), want one a percent and that one once",
			controlMeterTick0, len(ticks), at100, hundredTick, wonTick+2)
	}
	for i, v := range views {
		ran := v.Ran(ring.Entity(), ringGraph, ringCapturedPlay)
		var late []int
		for _, at := range ran {
			if at >= fullTick {
				late = append(late, at)
			}
		}
		t.Logf("client %d: ring %08X n%d ran at ticks %v (meter 99 at tick %d, round won at tick %d)", i, ring.Entity(), ringCapturedPlay, ran, fullTick, wonTick)
		if len(late) != 1 {
			t.Errorf("client %d: the ring %08X's capture sound (0xB78 n%d) ran %d times from the meter's 99 %% (tick %d) on (ticks %v), want once",
				i, ring.Entity(), ringCapturedPlay, len(late), fullTick, late)
		}
	}
}
