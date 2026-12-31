// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// swiftStrikeGraph is Genji's Swift Strike (0x01DB on his body 0x0225): its entry n9 takes the engine's elimination message
// (guidname.MessageEliminated, 0x93, the victim in param 0x15 bound to #393) and, when the victim passes its filter
// (m_acceptBitmask 1), sets #4072 true and the cooldown #61 to 0 (DATA, graph 0x01DB n9 -> n34 -> n18 -> n10).
const swiftStrikeGraph = 0x01DB

// Catches: a mission unit killed by a player's shots never telling the killer's body the engine's elimination message (0x93),
// so the hero's graphs that act on an elimination (Swift Strike's reset, the kill sound of 0x01C7 n130, the weapons'
// TrackStat counts) never ran: a made unit's death (match.stepMade -> combat.PetDied) told the dead unit's own graphs alone,
// and the message went only from combat.died (a player) and combat.botDied (a training bot). Storm Rising, one player as
// Genji (god mode keeps him alive, nothing moves or kills for him), his shuriken by commands at a Trooper made 6 m off.
func TestAMissionUnitKilledByGenjiResetsHisSwiftStrike(t *testing.T) {
	a, players := stormBench(t, stormStoryNormal, 1, false)
	p := players[0]
	setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
	for waited := 0.0; a.m.stage() < a.m.playStage(); waited += 0.5 {
		if waited > 150 {
			t.Fatalf("the mode graph is at stage %d 150 s in", a.m.stage())
		}
		if a.m.mode.Comp.Running(archives.MovieGraph) != nil {
			for range 30 {
				p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: skipButton}})
				a.step()
			}
			continue
		}
		if !p.hasBody && !p.picked.IsSet() {
			a.pick(p, guidname.HeroGenji)
		}
		a.run(0.5)
	}
	if p.hero.GUID != guidname.HeroGenji || p.bodyScript == nil || p.bodyScript.Comp.Running(swiftStrikeGraph) == nil {
		t.Fatalf("the player plays %X, Swift Strike runs: %v", p.hero.GUID, p.bodyScript != nil && p.bodyScript.Comp.Running(swiftStrikeGraph) != nil)
	}
	at := p.feet()
	unit := a.stormMake(guidname.HeroTrooper, [3]float64{at[0] + 6, at[1], at[2]}, at)
	if unit == nil {
		t.Fatal("no Trooper")
	}
	finalBlows := p.Stats().Value(guidname.StatFinalBlows)
	for end := a.now + 30; a.now < end && !unit.Died(); {
		chest := a.unitFeet(unit)
		chest[1] += 1.2
		yaw, pitch := aimAt(eyeOf(p), chest)
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: handFire,
			Yaw: wrapYaw(int(math.Round(yaw))), Pitch: int(math.Round(pitch))}})
		a.step()
	}
	if !unit.Died() {
		t.Fatalf("the Trooper did not die in 30 s of fire (pools %v)", a.m.combat.VitalsOf(p))
	}
	if v := a.m.combat.Vitals(unit.ID); v.Killer != p.body {
		t.Fatalf("the Trooper's killer is %X, not the player's body %X", v.Killer, p.body)
	}
	// the player's client goes on sending its commands, by which his body's graphs run
	a.holdFor(p, 0, 0.25)
	in := p.bodyScript.Comp.Running(swiftStrikeGraph)
	reset := false
	if v := in.FindVar(expr.InstanceScope, 4072, false); v != nil {
		reset = expr.Truthy(v.Value())
	}
	if !reset {
		t.Error("Swift Strike's elimination entry (0x01DB n9) never set #4072 after Genji killed the Trooper")
	}
	if got := p.Stats().Value(guidname.StatFinalBlows); got != finalBlows+1 {
		t.Errorf("the player's final blows went from %v to %v, not by one", finalBlows, got)
	}
}
