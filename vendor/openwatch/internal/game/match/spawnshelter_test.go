// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/nodes"
)

// Catches: a body in its own team's spawn room losing health to an enemy's blast (combat.sheltered, INFERRED from the user's
// description of the live game, and the room's own PhaseOut, 0xC8E n33 m_type ENEMY, begun by n40 while the room's message
// 0x723 holds #9014), and the shelter reaching past the room: the same blast takes its amount once the player stands outside
// every room and the room's graph has ended that PhaseOut (it watches #9014, so it ends a few frames after the body leaves,
// not on the frame it is moved).
func TestS34AnEnemysBlastHurtsNoBodyInItsOwnSpawnRoomAndHurtsItOutside(t *testing.T) {
	t.Parallel()
	s, p := botScene(t, chargeHero)
	enemy := spawnBotOf(t, s, p, tankHero)
	if !s.a.m.inServedRoom(p.team, p.mover.Position) {
		t.Fatalf("the player does not start in a room of its own team (at %v)", p.mover.Position)
	}
	blast := func() float64 {
		before := healthOf(s, p)
		at := p.mover.Position
		if hit := s.a.m.combat.Explode(enemy, [3]float64{at[0], at[1] + 1, at[2]}, func(float64) float64 { return 50 }, 3); hit == 0 {
			t.Fatalf("the blast reached nobody at %v", at)
		}
		return before - healthOf(s, p)
	}
	if lost := blast(); lost != 0 {
		t.Fatalf("the player in its own spawn room lost %v to an enemy's blast, want 0", lost)
	}
	outOfSpawnRoom(p)
	if s.a.m.inServedRoom(p.team, p.mover.Position) {
		t.Fatalf("the player is still in its room at %v", p.mover.Position)
	}
	for waited := 0.0; waited < 1; waited += 0.016 {
		if on, _ := nodes.PhasedOut(p.bodyScript.Comp, s.a.m.deps.Names); !on {
			break
		}
		s.a.run(0.016)
	}
	if on, _ := nodes.PhasedOut(p.bodyScript.Comp, s.a.m.deps.Names); on {
		t.Fatal("the room's PhaseOut is still on 1 s after the player left the room")
	}
	if lost := blast(); lost <= 0 {
		t.Fatalf("the player outside every room lost %v to an enemy's blast, want some", lost)
	}
}

// helixAtFeet fires one Helix Rocket at Soldier's own feet and returns the most health he was below his health before it (the
// room's heal of 400 a second would hide a hit within a few frames) and the highest upward speed he had in the next 40 frames.
func helixAtFeet(t *testing.T, inRoom bool) (dip, lift float64) {
	t.Helper()
	game := practice([2]int{1, 0})
	a := newBenchWith(t, game, func(d *Deps) { d.Bots = &bots.Table{}; d.Collision = stageLibrary(t, game) })
	p := a.join(1, "Soldier", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroSoldier76)
	a.run(1)
	if !inRoom {
		outOfSpawnRoom(p)
	}
	a.play(p, 0, 0.2)
	if got := a.m.inServedRoom(p.team, p.mover.Position); got != inRoom {
		t.Fatalf("in his own spawn room: %v, want %v (at %v)", got, inRoom, p.mover.Position)
	}
	a.aimed(p, 0, 16000, 5)
	before := benchHealthOf(a, p)
	frame := p.lastCommand.Frame
	for i := range 40 {
		b := 0
		if i == 0 {
			b = 0x02
		}
		frame++
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: b, Pitch: 16000, Subframe: commands.NoSubframe}})
		a.run(0.016)
		dip = max(dip, before-benchHealthOf(a, p))
		lift = max(lift, p.mover.Velocity[1])
	}
	return dip, lift
}

// Catches: Soldier's own Helix Rocket hurting or lifting him while he stands in his own spawn room (combat.sheltered: no damage
// from any source, his own included, and no push; INFERRED from the user's description of the live game), and the shelter
// switching off his own rocket's cost and lift outside it (40 and about 6 m/s, TestAHelixRocketAtHisFeetHurtsHimHalfItsBlastAndLiftsHim).
func TestS34HisOwnHelixRocketNeitherHurtsNorLiftsSoldierInHisSpawnRoom(t *testing.T) {
	t.Parallel()
	if dip, lift := helixAtFeet(t, true); dip > 0.001 || lift > 0.5 {
		t.Errorf("in his room his own rocket took %v health and lifted him at %.2f m/s, want 0 and none", dip, lift)
	}
	if dip, lift := helixAtFeet(t, false); dip < 39.9 || lift < 5.9 {
		t.Errorf("outside his room his own rocket took %v health and lifted him at %.2f m/s, want 40 and about 6", dip, lift)
	}
}
