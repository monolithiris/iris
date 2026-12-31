// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/props"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
)

// Catches (live, match 2EBB: "when our player ship is suppose to leave it seemed glitchy and players were thrown around"): the ship
// stood on its marker once the match was won; its records had no turn; the additive clip of 0x146E n14 posed its hulls and its
// records; the wall of node 105 stayed down on the server, so that a player walked out where his client has it shut; with hero bots
// in the match the ship's trail was too short for a player's view delay, so his commands met it where his client did not have it yet;
// and the others were shown a rider where the ship was that delay before. DATA: the lift-off's main motion (the blend set 0x8C7's
// m_mainMotionDatas).
func TestARetributionDropshipCarriesEveryoneAwayAfterTheWin(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision")
	}
	lib := gameModels(t)
	game, ok := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Retribution")
	}
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	a := newBenchCard(t, game, guidname.CardRetributionStoryNormal, func(d *Deps) { d.Collision = lib })
	a.tick = 400000 // commandsOf's first frame: the commands' view delay counts from the match's tick
	p, q := a.join(1, "A", 0), a.join(2, "B", 0)
	a.spawn(p)
	a.spawn(q)
	a.runToPlay()
	if a.m.baseWorld() == nil {
		t.Skip("the map's collision did not load")
	}
	var ship *mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if r.Definition == guidname.EntityDropship {
			ship = r
		}
	}
	if ship == nil {
		t.Fatal("no dropship object")
	}
	walking := false // B walks at the ramp till the ship has turned away under him
	ride := func(seconds float64, each func()) {
		for end := a.now + seconds; a.now < end; {
			for _, o := range []*Player{p, q} {
				a.combatHeal(o)
				c := commands.Command{Frame: max(commandsOf(o), uint32(a.m.tick)) + 1, Subframe: commands.NoSubframe, Extra: 168, Yaw: -16384}
				if walking && o == q {
					c.Forward = 127
				}
				if int(c.Frame) <= a.m.tick+1 {
					o.TakeCommands([]commands.Command{c})
				}
			}
			a.run(0.016)
			if each != nil {
				each()
			}
		}
	}
	for i, o := range []*Player{p, q} { // on the terrace
		o.mover.Relocate([3]float64{204, 5, -20.4 + 1.5*float64(i)})
	}
	ride(1, nil)
	bodies := []*Player{p, q}
	for _, hero := range []uint64{heroNamed(t, "Mercy"), guidname.HeroTrooper} {
		info, err := a.m.SpawnBot(p, hero, gamehost.BotOptions{Pocket: true, Passive: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range a.m.heroBots() {
			if b.entity == info.Entity {
				bodies = append(bodies, b)
			}
		}
	}
	a.jumpToPhase(archives.PhaseDropship)
	for end := a.now + 60; a.now < end && !ship.Flown; {
		ride(0.1, nil)
	}
	ride(archives.DropshipLanding+0.5, nil)
	if d := unitDist(ship.Position, archives.DropshipOrigin); d > 0.01 {
		t.Fatalf("the ship did not land: %.1f m from its marker", d)
	}
	for i, at := range [][3]float64{{212.7, 5.8, -24.4}, {212.6, 5.8, -20.4}, {212.6, 5.8, -22.2}, {210.6, 5.8, -24.4}} {
		bodies[i].mover.Relocate(at)
	}
	for end := a.now + 20; a.now < end && !a.m.over(); {
		ride(0.016, nil)
	}
	if !a.m.over() {
		t.Fatal("everyone aboard and no win")
	}

	won, stood := a.now, p.mover.Local()
	var record world.Movement
	var flight []mapobjs.Object // the ship, tick by tick
	ride(9, func() {
		since := a.now - won
		walking = since > 0.5 && since < 5
		rider := map[uint32]world.Movement{}
		for _, u := range a.m.RemoteMovements(p) {
			if u.Movement != nil {
				rider[u.Entity] = *u.Movement
			}
		}
		record = rider[ship.Entity()]
		if record.Pose.Present && record.Pose.Alias != uint32(guidname.AnimDropshipLiftOff&0xFFFFFFFF) {
			t.Fatalf("%.2f s after the win the ship's record names the clip %X", since, record.Pose.Alias)
		}
		for _, o := range bodies {
			at := o.mover.Local()
			if o.mover.Parent() != ship.Entity() || math.Abs(at[0]) > 2.5 || at[1] < -2.3 || at[1] > -1 || at[2] < -4.5 || at[2] > 7.5 {
				t.Fatalf("%.2f s after the win %s is not in the cabin: %.2f in the frame of %08X", since, o.name, at, o.mover.Parent())
			}
			shown, sent := rider[o.body]
			if !sent || o.mover.ParentSub() != 2 { // the cabin's node, which stands at the ship's own place
				continue
			}
			turn := record.Turn()
			seen := rotateVec(props.Quat{-turn[0], -turn[1], -turn[2], turn[3]}, [3]float64{shown.Position[0] - record.Position[0],
				shown.Position[1] - record.Position[1], shown.Position[2] - record.Position[2]})
			if d := unitDist(seen, at); d > 0.3 { // a runner is shown a few frames behind his newest command
				t.Fatalf("%.2f s after the win A's client is shown %s at %.2f in the ship, he is at %.2f", since, o.name, seen, at)
			}
		}
		flight = append(flight, ship.Object)
		if n := len(flight) - 1 - 168/16; n >= 0 { // where A's client has the ship: the view delay of his commands ago
			then, r := flight[n].Position, flight[n].Rotation
			at := rotateVec(props.Quat{float32(r[0]), float32(r[1]), float32(r[2]), float32(r[3])}, p.mover.Local())
			if d := unitDist(p.mover.Position, [3]float64{then[0] + at[0], then[1] + at[1], then[2] + at[2]}); d > 0.25 {
				t.Fatalf("%.2f s after the win A's command met the ship %.2f m from where his client has it", since, d)
			}
		}
		if d := unitDist(p.mover.Local(), stood); d > 0.1 {
			t.Fatalf("%.2f s after the win A, who holds no key, has slid %.2f m in the cabin", since, d)
		}
	})
	end := [3]float64{archives.DropshipOrigin[0] - 25.77, archives.DropshipOrigin[1] + 10.969, archives.DropshipOrigin[2] + 16.303}
	if d := unitDist(record.Position, end); d > 0.01 {
		t.Fatalf("the lift-off ends at %.2f, want %.2f", record.Position, end)
	}
	if yaw := float64(record.Yaw) * 360 / 65536; math.Abs(yaw+70.2) > 0.5 {
		t.Fatalf("the lift-off ends turned %.1f degrees, want -70.2", yaw)
	}
}
