// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
)

const (
	ringGraph        = 0xB78 // a control point's capture ring
	ringCapturedPlay = 28    // its Play effect on the capture's completing (two sounds, effect 0x3B1's chain)
)

// The capture ring of a point plays its capture-complete effect (graph 0xB78 n28, the sounds of the point being taken) on the
// attackers' client the moment the point falls: Hanamura (Assault, 1 v 1), the attacker alone on point A. The ring's n45 waits for
// its point's captured flag, #sender.id(99) (0xE8E sets it to 1 as the capture completes), and then runs n46, n29 and the Play
// effect n28, which is an RM item to every client. Catches: the ring's world answering another map object's variable with nothing
// (objectHost.EntityVar knew only the mode's), so the sender's id was unknown; and its state never reading the point's variable
// again (mapobjs world.PollsEntityVars), so the flag turning 1 woke nothing. cp2: the user heard no sound at a capture.
func TestTheCaptureRingPlaysItsEffectWhenThePointFalls(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapHanamura, guidname.ModeAssault, "Assault", false, []int{1, 1})
	if !ok {
		t.Skip("no Hanamura in the map list")
	}
	a := newBenchWith(t, game, nil)
	ps := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
	views := []*clientview.Client{viewOf(t, a, ps[0]), viewOf(t, a, ps[1])}
	for _, p := range ps {
		a.spawn(p)
		a.pick(p, chargeHero)
	}
	attacking := expr.ToInt(modeVar(a.m.modePlay.mode, modeAttacking), 1)
	attacker, view := ps[attacking], views[attacking]
	var stand, first *mapobjs.Runner
	a.onTick = func() {
		if stand != nil && attacker.hasBody {
			attacker.mover.Relocate(stand.Position)
		}
	}
	// the client acknowledges every update, as the transport does: the objects' frames wait for their creates' acks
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
	ringOf := func(point *mapobjs.Runner) *mapobjs.Runner {
		var best *mapobjs.Runner
		for _, r := range a.m.objects.Runners {
			if r.Instance(ringGraph) == nil {
				continue
			}
			if best == nil || dist2(r.Position, point.Position) < dist2(best.Position, point.Position) {
				best = r
			}
		}
		return best
	}
	const tick = 1.0 / 62
	now, fell := 0.0, 0.0
	for now < 300 && !a.m.Finished() && fell == 0 {
		a.skipIdle(ps[0], 1, stageSetup) // tf3: the assemble and the setup are not judged here
		a.step()
		ack()
		now += tick
		if modeStage(a) != stageRound {
			continue
		}
		end, _ := modeVar(a.m.modePlay.mode, modePhaseEnd).(expr.Entity)
		for _, r := range controlPoints(a) {
			if r.Entity() == end.ID {
				stand = r
				if first == nil {
					first = r
				}
			}
		}
		if first != nil && stand != first {
			fell = now
		}
	}
	if first == nil || fell == 0 {
		t.Fatalf("after %.1f s: point A %v, fell %v", now, first != nil, fell != 0)
	}
	ring := ringOf(first)
	if ring == nil {
		t.Fatal("no capture ring runs the graph 0xB78")
	}
	ran := view.Ran(ring.Entity(), ringGraph, ringCapturedPlay)
	if len(ran) != 1 {
		t.Fatalf("A fell at %.1f s: the attacker's client ran the ring %08X's capture effect (0xB78 n%d) %d times (ticks %v), want once",
			fell, ring.Entity(), ringCapturedPlay, len(ran), ran)
	}
	t.Logf("A fell at %.1f s; the ring %08X's capture effect reached the client at tick %d", fell, ring.Entity(), ran[0])
}

func dist2(a, b [3]float64) float64 {
	dx, dy, dz := a[0]-b[0], a[1]-b[1], a[2]-b[2]
	return dx*dx + dy*dy + dz*dz
}
