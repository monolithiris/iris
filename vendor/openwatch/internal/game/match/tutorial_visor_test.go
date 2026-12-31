// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/expr"
)

// visorKills is the ability step's count of the bots its Visor phase's player killed under the Visor (0xB58 n247: 0x523 while
// 0x1A9C, TutorialUltUsed, holds); its n184 moves the step on at 3, and n113 gives the charge back to try again when the Visor
// ended short of them.
const visorKills = 6379

// The Tutorial's Tactical Visor (0x259) kills its phase's three strafing bots for a remote player whose client draws them 200 ms
// behind (the command's view delay) and who does not aim at them: under the Visor the rifle's volley (0x0254 n25) fires along its
// launch object's direction, normalize(hard point 1 of GunTargets[0] - the eye), which his client evaluates on the bots as it drew
// them; the server's hit test rewinds them to that view, so the direction must be evaluated there too (combat.SeenEvaluator).
// Catches: the direction evaluated on the bots' present places, 0.9 m off the line at 4.3 m/s, so the rewound bots were missed
// (the live run of 2026-11-03: the Visor fired twice, 5 s of fire each, one bot killed).
func TestTheVisorKillsTheTutorialsBotsAsTheShootersClientDrewThem(t *testing.T) {
	t.Parallel()
	w := walkBench(t)
	for !w.m.over() && w.phase() < 4 {
		switch w.phase() {
		case 1:
			w.stepOne()
		case 2:
			w.stepTwo()
		case 3:
			w.stepThree()
		}
	}
	for start := w.now; w.phase() == 4 && !w.on(0x0B58, 14, 192, 193, 194); {
		if w.now-start > 300 {
			w.stuck("the ability step before its Visor phase", 300)
		}
		w.abilityStepOnce()
	}
	b := w.liveBot()
	if b == nil {
		t.Fatal("the Visor phase has no bot")
	}
	w.fightBot(b, 4, btnUltimate, 1)
	w.fightBot(b, 4, 0, 30)
	if !w.bodyVar(842) {
		t.Fatalf("the Visor is not on: charge %.0f of %.0f", ultCharge(w.p.bodyScript), w.p.bodyScript.UltCost())
	}
	const viewDelay = 200 // ms
	for w.bodyVar(842) && w.phase() == 4 {
		b := w.liveBot()
		if b == nil {
			break
		}
		w.p.mover.Relocate(firingSpot)
		chest := [3]float64{b.Position[0], b.Position[1] + 1, b.Position[2]}
		w.p.TakeCommands([]commands.Command{{Frame: uint32(w.tick + 1), Buttons: btnPrimary, Yaw: w.aim(chest) + 3600, Pitch: w.pitch(chest),
			Extra: viewDelay, Subframe: commands.NoSubframe}}) // 20 degrees off the bot
		w.step()
	}
	if kills := expr.Float(w.stepVar(0x0B58, visorKills)); kills < 2 {
		t.Fatalf("the Visor killed %v bots in its time at a %d ms view delay", kills, viewDelay)
	}
}
