// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/ids"
)

// At a Competitive Escort's side swap every player is back at the hero select with the last hero chosen and the assemble timer
// the mode's data gives, and has no pawn until it locks a hero in, as stock does between rounds:
// - stage 1 again: 0xF4A n53 sends 0x669 to the controllers; 0xC90 n27 -> n72 clears the hero 0x3AC and aborts n95 over
// StateHero n0, so the pawn goes (dropPawn; TestARoundResetTakesThePawnAndAPickMakesANewOne, MEASURED in vm's 2026-10-16
// Anubis round 2: with the pawn kept the screen never opened);
// - 0x288B n83 (state 40, on IsAssemblingHeroes 0x6321) -> n84 LockedHeroSelection 0x842 := false, n237/n238 HeroSelectHero
// 0x3369 := HeroOf (the last body's hero, controllerFacts.HeroOf), and the screen opens (HeroSelectActive 0x986, v2438);
// - the timer: n294/n295 set 0x517 for the assemble stage; the stage ends when 0x517 runs out (n15 ChaseVar).
//
// The lock comes from the client's pick 1361 (0x288B n31 -> n41 -> n214 -> n36 -> n40 -> n178) or the relock n270 (!0x842 and
// 0x3AC == 0x3369), which 0x669's 0x3AC := 0 rules out, so without a pick no StateHero runs again: the player stays at the
// screen through the attack (the stock client's own resend of the pick at round 2 is a live check, OPEN.md cm7/cm8).
func TestACompetitiveEscortSideSwapReopensTheHeroSelectWithTheLastHero(t *testing.T) {
	t.Parallel()
	c, log := competitiveRoundOneOver(t, 0)
	a, r := c.a, c.a.m.modePlay.mode
	last := map[*Player]uint64{}
	for _, team := range c.players {
		for _, p := range team {
			last[p] = p.hero.GUID
		}
	}
	for i := 0; i < 62*30 && modeStage(a) != 1; i++ {
		a.skipIdle(c.players[0][0], 4) // the round's end: the swap is judged, not its length
		c.tick(1)
	}
	if modeStage(a) != 1 {
		t.Fatalf("stage %d 30 s after round 1's end, want the assemble stage 1 again", modeStage(a))
	}
	timer := expr.Float(modeVar(r, 0x517))
	c.tick(1)
	log("round 2 assemble")
	open := ids.Default().Var("heroselect.open")
	for _, team := range c.players {
		for _, p := range team {
			if p.hasBody {
				t.Errorf("%s kept its pawn into round 2's assemble (0xC90 n27 -> n72: 0x669 ends StateHero)", p.name)
			}
			if p.controller == nil {
				t.Fatalf("%s has no controller graph", p.name)
			}
			if v := p.controller.Comp.EntityVar(open, false); v == nil || !expr.Truthy(v.Value()) || p.controller.NotSent(open) {
				t.Errorf("%s: the hero select's open flag v%d is not on and sent at round 2's assemble", p.name, open)
			}
			if v := p.controller.Comp.EntityVar(0x842, false); v != nil && expr.Truthy(v.Value()) {
				t.Errorf("%s: LockedHeroSelection 0x842 still on (0x288B n83 -> n84 clears it)", p.name)
			}
			if got := heroSelectHero(p); got != last[p] {
				t.Errorf("%s: HeroSelectHero 0x3369 = %X, want the last hero %X (0x288B n237/n238: HeroOf)", p.name, got, last[p])
			}
		}
	}
	start := a.m.now
	for i := 0; i < 62*90 && modeStage(a) == 1; i++ {
		c.tick(1)
	}
	if took := a.m.now - start; timer <= 0 || math.Abs(took-timer) > 1 {
		t.Errorf("round 2's assemble took %.1f s, want the 0x517 timer the mode set (%.1f s, n294/n295)", took, timer)
	}
	for i := 0; i < 62*150 && modeStage(a) != 3; i++ {
		a.skipIdle(c.players[0][0], 2) // round 2's setup (its assemble, timed above, runs out by itself)
		c.tick(1)
	}
	log("round 2 attack")
	for _, team := range c.players {
		for _, p := range team {
			if p.hasBody {
				t.Errorf("%s has a pawn in round 2 without a pick (no lock: n270 needs 0x3AC, which 0x669 cleared)", p.name)
			}
		}
	}
	pickAgain(t, c)
}

// heroSelectHero is the controller's HeroSelectHero 0x3369, an owner variable or the hero select graph 0x288B's own.
func heroSelectHero(p *Player) uint64 {
	if v := p.controller.Comp.EntityVar(0x3369, false); v != nil {
		return heroGUIDOf(v.Value())
	}
	for _, inst := range p.controller.Comp.Instances() {
		if inst.Graph.Index != 0x288B {
			continue
		}
		for _, v := range inst.Vars() {
			if v.ID == 0x3369 {
				return heroGUIDOf(v.Value())
			}
		}
	}
	return 0
}

func heroGUIDOf(v expr.Value) uint64 {
	if g, ok := v.(expr.Asset); ok {
		return g.GUID
	}
	return uint64(expr.Int(v))
}
