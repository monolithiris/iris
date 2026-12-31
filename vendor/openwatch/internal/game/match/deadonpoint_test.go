// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
)

// Catches: a dead body counted on a control point (PR #110: "dead bodies seem to contest the point"). The point's aura graph
// 0xF00 runs on every body of kind 1 and a team (0xE8E n2, n3, ApplyAura n77/n78); its inside test n16 (STUStatescriptStateTrackCharacterMoverInArea) holds n18
// (STUConfigVarGetEntityCombinedHealth() > 0: the body's health), whose n17 Stack 0x301E (12318) the team-list switch n14 needs, so a body whose
// health is 0 sends no 0x8AE/0x8AF and leaves the point's team lists 9836/9837 (0xE8E n103/n104). On Ilios team 0's hero holds
// the round's point, team 1's hero steps on it and is killed there: its body leaves list 9837 and the contest flag 0x2690
// falls, while team 0's stays in 9836.
func TestADeadBodyLeavesTheControlPointsTeamList(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	a := newBenchWith(t, game, serverOnly(nil))
	ps := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
	for _, p := range ps {
		a.spawn(p)
		a.pick(p, chargeHero)
	}
	var stand *mapobjs.Runner
	step := false
	a.onTick = func() {
		if stand == nil {
			return
		}
		at, _, _ := stand.Pose()
		if ps[0].hasBody {
			ps[0].mover.Relocate(at)
		}
		if step && ps[1].hasBody && !a.m.combat.IsDead(ps[1]) {
			ps[1].mover.Relocate(at)
		}
	}
	listed := func(id int, body uint32) bool {
		arr, _ := compVar(stand.Comp, id).(expr.Array)
		return slices.ContainsFunc(arr, func(v expr.Value) bool { return expr.ToEntity(v) == body })
	}
	const tick = 1.0 / 62
	now, killAt := 0.0, 0.0
	for now < 300 && !a.m.Finished() {
		a.skipIdle(ps[0], 1, stageSetup)
		a.step()
		now += tick
		if modeStage(a) != stageRound {
			continue
		}
		if stand = activePoint(a); stand == nil {
			continue
		}
		if !step && modeNum(a, controlMeter0) >= 20 {
			step = true
		}
		if step && killAt == 0 && listed(9837, ps[1].body) {
			killAt = now
			if !a.m.combat.Kill(ps[1], nil) {
				t.Fatal("the kill was refused")
			}
		}
		if killAt > 0 && now-killAt > 1 {
			break
		}
	}
	switch {
	case killAt == 0:
		t.Fatal("team 1's hero never joined the point's list 9837")
	case !a.m.combat.IsDead(ps[1]):
		t.Fatal("team 1's hero is not dead a second after the kill")
	case listed(9837, ps[1].body):
		t.Error("a second after its death team 1's body is still in the point's list 9837: the dead contest the point")
	case expr.Truthy(compVar(stand.Comp, 0x2690)):
		t.Error("a second after team 1's only hero died on the point its contest flag 0x2690 is still up")
	case !listed(9836, ps[0].body):
		t.Error("team 0's living hero left the point's list 9836")
	}
}
