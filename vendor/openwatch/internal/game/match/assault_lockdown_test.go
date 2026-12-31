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

// lockdownCriterion is Lockdown's criterion (0xF4A n457 and n454: defend every point of an Assault map without losing one).
const lockdownCriterion = 0x0D80000000001CA5

// lockdownRound plays a Quick Play Hanamura Assault 1 v 1 to a time-out with no point lost: both heroes are picked before the round
// (0xF4A n76 snapshots the round's bodies into v7300 at stage 3), the attacker stays in its spawn, and the round's timer is cut by
// the phase-time test command (SetRemainingTime: the graph's own timer, so its own time-out path runs). It returns the criteria
// each player was reported, by team.
func lockdownRound(t *testing.T) (defender, attacker []uint64) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapHanamura, guidname.ModeAssault, "Assault", false, []int{1, 1})
	if !ok {
		t.Skip("no Hanamura in the map list")
	}
	a := newBenchCard(t, game, guidname.CardQuickPlay, serverOnly(nil))
	ps := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
	for _, p := range ps {
		a.spawn(p)
		a.pick(p, chargeHero)
	}
	attacking := expr.ToInt(modeVar(a.m.modePlay.mode, modeAttacking), 1)
	def, att := ps[1-attacking], ps[attacking]
	got := map[uint64][]uint64{}
	const tick = 1.0 / 62
	cut := false
	for now := 0.0; now < 900 && !a.m.Finished(); now += tick {
		a.step()
		for _, pr := range a.m.TakeProgress() {
			got[pr.Account] = append(got[pr.Account], pr.Criteria...)
		}
		if !cut && modeStage(a) == stageRound {
			if _, err := a.m.SetRemainingTime(def, 1); err != nil {
				t.Fatal(err)
			}
			cut = true
		}
		if cut && modeStage(a) > stageRoundEnd && len(got[def.account]) > 0 {
			break
		}
	}
	if !cut {
		t.Fatalf("the round never began (stage %d)", modeStage(a))
	}
	return got[def.account], got[att.account]
}

// Lockdown on a time-out with no point lost: 0xF4A n456 passes (the defenders win by default, no capture) and n457's Criteria
// names the bodies of the PlayerKind filter (accept 0x40000) that are on the winning team and in the round's snapshot v7300.
// Catches: the match's flag index giving no body the player kind bit, so n457's flag-only search was empty and nobody met it.
func TestAnAssaultTimeOutWithNoPointLostMeetsLockdownForTheDefender(t *testing.T) {
	t.Parallel()
	defender, _ := lockdownRound(t)
	met := false
	for _, c := range defender {
		met = met || c == lockdownCriterion
	}
	if !met {
		t.Fatalf("the defender was reported %x, want %x among them", defender, uint64(lockdownCriterion))
	}
}

// Lockdown is the defenders' alone: n457's filter keeps only the bodies on the winning team (GetTeam(param 8) == v7525) of the
// round's snapshot. Catches: the flag-only search testing the filter's masks and not its condition, so the attacker met it too.
func TestAnAssaultTimeOutMeetsLockdownNotForTheAttacker(t *testing.T) {
	t.Parallel()
	defender, attacker := lockdownRound(t)
	for _, c := range attacker {
		if c == lockdownCriterion {
			t.Fatalf("the attacker met Lockdown (the defender was reported %x)", defender)
		}
	}
	met := false
	for _, c := range defender {
		met = met || c == lockdownCriterion
	}
	if !met {
		t.Fatalf("the defender was reported %x, want %x among them", defender, uint64(lockdownCriterion))
	}
}

// doubleCapCriterion is Double Cap's criterion (the body graph 0xBA4 n33: two points captured in one life).
const doubleCapCriterion = 0x0D80000000001CA6

// Double Cap from two captures in one life: the point's 0xE8E n173 sends 0xC3F to the capturing team's bodies on it when it falls
// (vG10400, its on-point list), and the body graph 0xBA4 counts it (n31 -> n29 v17679 += 1, n28 >= 2 -> n33 Criteria). On a Quick
// Play Hanamura Assault 1 v 1, the attacker held on A until it falls and then on B meets it; the defender does not. Catches: 0xC3F
// not reaching the capturing body from a map object, or 0xBA4 not counting it.
func TestTwoAssaultCapturesInOneLifeMeetDoubleCap(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapHanamura, guidname.ModeAssault, "Assault", false, []int{1, 1})
	if !ok {
		t.Skip("no Hanamura in the map list")
	}
	a := newBenchCard(t, game, guidname.CardQuickPlay, serverOnly(nil))
	ps := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
	for _, p := range ps {
		a.spawn(p)
		a.pick(p, chargeHero)
	}
	attacking := expr.ToInt(modeVar(a.m.modePlay.mode, modeAttacking), 1)
	def, att := ps[1-attacking], ps[attacking]
	var stand *mapobjs.Runner
	a.onTick = func() {
		if stand != nil && att.hasBody {
			att.mover.Relocate(stand.Position)
		}
	}
	got := map[uint64][]uint64{}
	met := func(p *Player) bool { return slices.Contains(got[p.account], doubleCapCriterion) }
	const tick = 1.0 / 62
	body, deaths := att.body, 0
	now := 0.0
	for ; now < 900 && !a.m.Finished() && !met(att); now += tick {
		a.step()
		for _, pr := range a.m.TakeProgress() {
			got[pr.Account] = append(got[pr.Account], pr.Criteria...)
		}
		if att.body != body {
			body, deaths = att.body, deaths+1
		}
		if modeStage(a) != stageRound {
			continue
		}
		end, _ := modeVar(a.m.modePlay.mode, modePhaseEnd).(expr.Entity)
		for _, r := range controlPoints(a) {
			if r.Entity() == end.ID {
				stand = r
			}
		}
	}
	if !met(att) {
		t.Fatalf("after %.1f s (finished %v, new bodies %d): the attacker was reported %x, want %x among them", now, a.m.Finished(), deaths, got[att.account], uint64(doubleCapCriterion))
	}
	if met(def) {
		t.Fatalf("the defender met Double Cap")
	}
}
