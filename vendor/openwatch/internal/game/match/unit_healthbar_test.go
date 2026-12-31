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
	"openwatch/internal/game/messages"
	"openwatch/internal/jamcodec"
)

// Catches: a mission unit hurt by a hero's graph package (Winston's Tesla Cannon) never showing its health bar to him. The
// plate graph 0x0D24 shows an enemy's bar while its body was damaged by the local player within 5 s (n45,
// STUConfigVarEntityDamagedRecentlyByLocalPlayer), which the client knows only from the 25001 hits it is sent (combat/made.go,
// modifyMade). A package on a training bot went through combat's damage and sent one; on a made body it went through
// modifyMade, which sent none: the beam took the Trooper's health with no 25001. Storm Rising, one player as Winston (god
// mode keeps him alive, nothing moves, heals or kills for him), his primary fire by commands at a Trooper made 4 m off.
func TestAMissionUnitHurtByAHerosGraphPackageIsAHitToHisClient(t *testing.T) {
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
			a.pick(p, guidname.HeroWinston)
		}
		a.run(0.5)
	}
	if p.hero.GUID != guidname.HeroWinston {
		t.Fatalf("the player plays %X", p.hero.GUID)
	}
	at := p.feet()
	unit := a.stormMake(guidname.HeroTrooper, [3]float64{at[0] + 4, at[1], at[2]}, at)
	if unit == nil {
		t.Fatal("no Trooper")
	}
	box := a.boxes[p]
	from := len(box.sent)
	first := uint32(a.tick + 1)
	for end := a.now + 2; a.now < end && !unit.Died(); {
		chest := a.unitFeet(unit)
		chest[1] += 1.2
		yaw, pitch := aimAt(eyeOf(p), chest)
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: handFire,
			Yaw: wrapYaw(int(math.Round(yaw))), Pitch: int(math.Round(pitch))}})
		a.step()
	}
	v := a.m.combat.Vitals(unit.ID)
	if v == nil || v.Total() >= v.MostTotal() {
		t.Fatalf("the Tesla Cannon did not hurt the Trooper in 2 s (vitals %v)", v)
	}
	hits := 0
	for _, m := range box.sent[from:] {
		if m.id != messages.HitMessageID {
			continue
		}
		target, _ := jamcodec.MessageAt(m.value, "+0x78")["+0x0"].(jamcodec.Message)
		frame, _ := m.value["+0x84"].(uint64)
		if target["+0x0"] == uint64(unit.ID) && frame >= uint64(first) && frame <= uint64(a.tick+1) {
			hits++
		}
	}
	if hits == 0 {
		t.Errorf("the beam took %.0f of the Trooper's %.0f and Winston's client was sent no 25001 naming its body %08X in a frame of the fire",
			v.MostTotal()-v.Total(), v.MostTotal(), unit.ID)
	}
}
