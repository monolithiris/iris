// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
)

// #266, through the movement and the weapon paths: Soldier: 76 walks into the made door beside Black Forest's mega health pack for
// ten seconds and it neither lets him through nor takes damage; a round of his rifle at a player behind the standing door stops in
// it (the round's prop damage is its impulse strength, 10 at level 2, of the door's 25), and the third round breaks it.
func TestBlackForestMegaRoomDoorHoldsAWalkerAndStopsARound(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision")
	}
	lib := gameModels(t)
	game, ok := testDeps(t).Maps.Find(0x080000000000070C, guidname.ModeDeathmatch, "", true, []int{2})
	if !ok {
		t.Skip("the data has no Black Forest Deathmatch")
	}
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	a := newBenchCard(t, game, 7, func(d *Deps) { d.Collision = lib })
	A, B := a.join(1, "A", 0), a.join(2, "B", 0)
	for _, p := range []*Player{A, B} {
		a.spawn(p)
		a.pick(p, guidname.HeroSoldier76)
	}
	for sec := 0; sec < 90 && modeStage(a) < stageRound; sec++ {
		a.run(1)
	}
	a.run(3)
	if A.mover == nil || B.mover == nil || A.lastCommand == nil || B.lastCommand == nil {
		t.Fatal("the players have no bodies")
	}
	var made *spawnedEntity // the door on the ramp side, its line at z 9.24
	for _, e := range a.m.spawned {
		if e.definition == 0x0400000000001B43 && !e.removed && math.Abs(e.position[0]-21.25) < 0.5 && math.Abs(e.position[2]-9.24) < 0.5 {
			made = e
		}
	}
	if made == nil {
		t.Fatal("no door stands at (21.25, 9.24)")
	}
	door := func() (float64, bool) {
		z := a.m.props.Zones[made.object().Placeable]
		if z == nil {
			t.Fatal("the door has no zone")
		}
		return z.Health, z.Broken
	}
	send := func(p *Player, c commands.Command) {
		c.Frame, c.Subframe = p.lastCommand.Frame+1, commands.NoSubframe
		p.TakeCommands([]commands.Command{c})
		a.run(0.016)
	}

	// outside on the ramp, facing the door (its line z 9.24), walking into it
	A.mover.Relocate([3]float64{21.25, 10.66, 12.5})
	B.mover.Relocate([3]float64{21.25, 9.05, 4.6})
	for i := 0; i < 625; i++ {
		send(A, commands.Command{Forward: 127, Yaw: 32768})
	}
	if z := A.mover.Position[2]; z < 9.5 {
		t.Fatalf("the walker got to z %.2f, through the door", z)
	}
	if health, broken := door(); health != 25 || broken {
		t.Fatalf("after ten seconds of walking into it the door is at %.0f (broken %t), want 25", health, broken)
	}

	A.mover.Relocate([3]float64{21.25, 10.66, 12.5})
	for i := 0; i < 30; i++ {
		send(A, commands.Command{Yaw: 32768, Pitch: 2900})
	}
	for round, want := range []float64{15, 5, -5} {
		before := benchHealthOf(a, B)
		send(A, commands.Command{Yaw: 32768, Pitch: 2900, Buttons: btnPrimary})
		for i := 0; i < 40; i++ {
			send(A, commands.Command{Yaw: 32768, Pitch: 2900})
		}
		health, broken := door()
		if health != want || broken != (want <= 0) {
			t.Fatalf("round %d: the door is at %.0f (broken %t), want %.0f", round+1, health, broken, want)
		}
		if lost := before - benchHealthOf(a, B); !broken && lost != 0 {
			t.Fatalf("round %d: the player behind the standing door lost %.0f", round+1, lost)
		}
	}
}
