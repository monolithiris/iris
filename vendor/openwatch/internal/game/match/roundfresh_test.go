// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// A round reset gives every hero a fresh spawn. The competitive Escort's side swap (graph
// 0xF4A n153 -> n101) sends no 0x5D1 at all: its round reset (0x669) takes every pawn, the hero select opens again and the pick
// makes a new body, which starts as a first spawn (a pick with no body carries no charge: keepUltimate runs only when a body is
// replaced). ov1: the new body has no charge and no order back was given to the old one.
func TestACompetitiveEscortRoundChangeGivesEveryHeroAFreshSpawn(t *testing.T) {
	t.Parallel()
	c := newCartRun(t, func(d *Deps) { d.Settings.Rules = map[int]expr.Value{0x2548: true} })
	a, r := c.a, c.a.m.modePlay.mode
	var orders []uint32
	a.m.onComeBack = func(target, sender uint32) { orders = append(orders, target) }
	c.set(0, 0)
	var all []*Player
	for _, team := range c.players {
		for _, p := range team {
			p.bodyScript.SetUltCharge(0.5 * p.bodyScript.UltCost())
			all = append(all, p)
		}
	}
	if _, err := a.m.SetRemainingTime(c.players[0][0], 0.5); err != nil {
		t.Fatalf("set the clock: %v", err)
	}
	attacking := expr.Int(modeVar(r, modeAttacking))
	for n := 0; n < 62*80 && expr.Int(modeVar(r, modeAttacking)) == attacking; n++ {
		c.tick(1)
	}
	for n := 0; n < 62*40; n++ {
		c.tick(1)
	}
	if len(orders) != 0 {
		t.Logf("the mode ordered %d bodies back at the Escort's round change", len(orders))
	}
	heroes := map[*Player]uint64{}
	for _, p := range all {
		heroes[p] = p.hero.GUID
		if p.hasBody {
			t.Errorf("%s still has a body after the round change", p.name)
		}
		a.pick(p, p.hero.GUID)
	}
	for n := 0; n < 62*30; n++ {
		c.tick(1)
	}
	for _, p := range all {
		if !p.hasBody || p.bodyScript == nil {
			t.Errorf("%s has no body after the pick", p.name)
			continue
		}
		if got := ultCharge(p.bodyScript); got != 0 {
			t.Errorf("%s starts the second round with ultimate charge %v, want 0", p.name, got)
		}
	}
}

// An Elimination round's change is the same fresh spawn: the survivor's pawn goes with the round's reset (0x669 from the mode
// entity, dropPawn) and the next round's body starts with no charge. ov1: the reset was not marked fresh before, so the survivor
// kept half of its ultimate into the next round.
func TestAnEliminationRoundChangeGivesTheSurvivorAFreshSpawn(t *testing.T) {
	t.Parallel()
	const eliminationMode, ecopointMap = guidname.ModeElimination, guidname.MapEcopointAntarctica
	game, ok := testDeps(t).Maps.Find(ecopointMap, eliminationMode, "", false, []int{3, 3})
	if !ok {
		t.Skip("no Elimination data")
	}
	a := newBenchWith(t, game, nil)
	if a.m.modePlay.mode == nil {
		t.Fatal("no mode script")
	}
	var ps []*Player
	for i := 0; i < 2; i++ {
		p := a.join(uint64(i+1), string(rune('A'+i)), i%2)
		a.spawn(p)
		a.pick(p, chargeHero)
		ps = append(ps, p)
	}
	for sec := 0; sec < 90 && modeStage(a) < stageRound; sec++ {
		a.run(1)
	}
	if got := modeStage(a); got != stageRound {
		t.Fatalf("stage %d after 90 s, want the round (%d)", got, stageRound)
	}
	dead, survivor := ps[0], ps[1]
	a.run(1)
	survivor.bodyScript.SetUltCharge(0.5 * survivor.bodyScript.UltCost())
	before := ultCharge(survivor.bodyScript)
	old := survivor.body
	a.m.combat.Kill(dead, survivor)
	dropped := false
	for i := 0; i < 90*62; i++ {
		a.step()
		if !survivor.hasBody {
			dropped = true
		}
		if dropped && survivor.hasBody && survivor.body != old && modeStage(a) == stageRound {
			break
		}
	}
	if !survivor.hasBody || survivor.body == old {
		t.Fatalf("the survivor has no new body in the next round (dropped %v, stage %d)", dropped, modeStage(a))
	}
	if got := ultCharge(survivor.bodyScript); before <= 0 || got != 0 {
		t.Errorf("the survivor starts the next round with ultimate charge %v (%v before), want 0", got, before)
	}
}
