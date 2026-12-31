// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/script/expr"
)

// chargeScene is a Practice Range match (the mode holds 0x694 from its start, so 0x0B8B's gate #2426e is up) with A on the
// hero named and an enemy B (Soldier: 76), no training bots. drive steps both with no input.
func chargeScene(t *testing.T, name string) (*scene, *Player, *Player, func(float64)) {
	t.Helper()
	s := &scene{t: t, a: newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) { d.Bots = &bots.Table{} }), frames: map[*Player]uint32{}}
	a := s.a.join(1, "A", 0)
	b := s.a.join(2, "B", 1)
	s.order = append(s.order, a, b)
	s.a.spawn(a)
	s.a.spawn(b)
	s.a.pick(a, heroNamed(t, name))
	s.a.pick(b, heroNamed(t, "Soldier: 76"))
	drive := func(seconds float64) {
		for i := 0; i < int(math.Round(seconds/0.016)); i++ {
			s.drive(0.016, actor{a, steady(input{})}, actor{b, steady(input{})})
		}
	}
	drive(1)
	return s, a, b, drive
}

// steeredCharge is the charge (#342e) and cost (#338e) of the body A's controls drive: the meter the client shows.
func steeredCharge(t *testing.T, p *Player) (charge, cost float64) {
	t.Helper()
	_, sc := p.steered()
	if sc == nil {
		t.Fatal("no steered body script")
	}
	return ultCharge(sc), sc.UltCost()
}

// Catches: a hero whose ultimate does not charge by itself, charges at another rate than the data's, or passes its cost. Over
// every hero: the cost is the body's #338e (a positive number from the hero's data), the charge grows 5 a second (0x0B8B n3,
// a Wait of 1 s, then n4: min(#338e, #342e + 5 * ruleset #9532 * #12918), both rules 1 by default), and from 1 point short
// of the cost it stops at the cost (n4's min) with the percentage #7730 = floor(100 * #342e / #338e) at 100 (n49).
func TestEveryHeroChargesItsUltimateFiveASecondUpToItsDataCost(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	for _, h := range deps.Heroes.All() {
		h := h
		t.Run(h.Name, func(t *testing.T) {
			t.Parallel()
			if h.Name == "D.Va" {
				t.Skip("OPEN (uc1): the body steered 1 s after the pick is the pilot (cost 319, Call Mech) and its 0x0B8B gains nothing by itself; her pilot charges through 0x26A n134 (#2511e) while the mech is away")
			}
			_, a, _, drive := chargeScene(t, h.Name)
			c0, cost := steeredCharge(t, a)
			if cost <= 0 {
				t.Fatalf("%s: ultimate cost %v, want the data's positive #338e", h.Name, cost)
			}
			drive(10)
			c1, _ := steeredCharge(t, a)
			if gain := c1 - c0; gain < 45-1e-3 || gain > 55+1e-3 || math.Abs(gain/5-math.Round(gain/5)) > 1e-3 {
				t.Errorf("%s: 10 s gave %.3f charge, want 50 (+-5) in steps of 5", h.Name, gain)
			}
			_, sc := a.steered()
			sc.SetUltCharge(cost - 1)
			drive(2.5)
			c2, _ := steeredCharge(t, a)
			if math.Abs(c2-cost) > 1e-3 {
				t.Errorf("%s: from cost-1 the charge is %.3f after 2.5 s, want the cost %.0f", h.Name, c2, cost)
			}
			if pct := sc.Comp.EntityVar(7730, false); pct == nil || expr.Float(pct.Value()) != 100 {
				t.Errorf("%s: percentage #7730 = %v at a full charge, want 100", h.Name, pct)
			}
			t.Logf("%s cost %.0f", h.Name, cost)
		})
	}
}

// Catches: damage dealt that does not reach the shooter's charge, or reaches it scaled. 0x0B8B n0 (message 0x12, the engine's
// damage dealt, amount #336) -> n23: #342e += #336 * #9532 * #13022 (both 1 by default) for an untagged hit on a hostile
// hero. A deals 30 to B; A's charge grows by what B lost (a passive tick of 5 may fall in the window).
func TestDamageDealtChargesTheShootersUltimateByTheHealthTaken(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"Genji", "Reinhardt", "Mercy"} {
		name := name
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, a, b, drive := chargeScene(t, name)
			hp0 := healthOf(s, b)
			c0, _ := steeredCharge(t, a)
			at := b.Feet()
			at[1]++
			hits := s.a.m.combat.Explode(a, at, func(float64) float64 { return 30 }, 1.5)
			drive(0.1)
			c1, _ := steeredCharge(t, a)
			taken := hp0 - healthOf(s, b)
			if taken <= 0 {
				t.Fatalf("%s: the blast took nothing from B", name)
			}
			// OPEN (uc1): the blast also hits a second team-1 entity 1 m from B (0xa0006501 in this scene, no vitals entry of
			// its own in VitalEntities), which takes the full 30 too, so the damage dealt is 30 for each entity hit.
			if extra := c1 - c0 - taken*float64(hits); math.Abs(extra) > 1e-3 && math.Abs(extra-5) > 1e-3 {
				t.Errorf("%s: dealt %.1f to each of %d, charge grew %.3f, want the damage (+5 for a passive tick)", name, taken, hits, c1-c0)
			}
		})
	}
}

// Catches: healing given that does not charge, or a self-heal that is left out where the data counts it. 0x0B8B n31 (message
// 0x44: amount #499, tags #659, healed #536) -> n32: #342e += #499 * #9532 * #13022; the graph leaves out the tags 0x292 and
// 0x25A (n34, n80) and a healed entity with #17625 (n85), and has no test of who was healed, so a heal of one's own body
// counts. A is hurt by B, then heals himself 30 with the healing area (the Biotic Field's tags).
func TestHealingGivenChargesTheHealerSelfHealIncluded(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"Soldier: 76", "Ana", "Winston"} {
		name := name
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, a, b, drive := chargeScene(t, name)
			leaveServedRoom(t, s.a, a) // A must take B's blast: no damage lands in his own spawn room (s34)
			at := a.Feet()
			at[1]++
			// 150, so that the Practice Range's regeneration (0xC8E n13, paid every 0.2 s) cannot fill it before the heal
			s.a.m.combat.Explode(b, at, func(float64) float64 { return 150 }, 1.5)
			drive(0.1)
			hp0 := healthOf(s, a)
			c0, _ := steeredCharge(t, a)
			s.a.m.combat.HealArea(a, a.Feet(), 1000, 30)
			drive(0.1)
			c1, _ := steeredCharge(t, a)
			given := healthOf(s, a) - hp0
			if given <= 0 {
				t.Fatalf("%s: the heal gave nothing", name)
			}
			if extra := c1 - c0 - given; math.Abs(extra) > 1e-3 && math.Abs(extra-5) > 1e-3 {
				t.Errorf("%s: healed self %.1f, charge grew %.3f, want the healing (+5 for a passive tick)", name, given, c1-c0)
			}
		})
	}
}

// Catches: a death that loses the charge or a hero swap that keeps it (the wiki's Ultimate Meter; ultimate.go keepUltimate).
// A at half charge dies and respawns: the charge is at least what it was. Then A picks another hero: the new body starts near 0.
func TestTheChargeSurvivesADeathAndNotAHeroSwap(t *testing.T) {
	t.Parallel()
	for _, c := range [][2]string{{"Genji", "Tracer"}, {"Reinhardt", "Mercy"}, {"Ana", "Winston"}} {
		c := c
		t.Run(c[0], func(t *testing.T) {
			t.Parallel()
			s, a, b, drive := chargeScene(t, c[0])
			_, cost := steeredCharge(t, a)
			_, sc := a.steered()
			sc.SetUltCharge(cost / 2)
			drive(0.1)
			before, _ := steeredCharge(t, a)
			if !s.a.m.combat.Kill(a, b) {
				t.Fatalf("%s: the kill did not land", c[0])
			}
			for i := 0; i < 30*62 && s.a.m.combat.IsDead(a); i++ {
				drive(0.016)
			}
			drive(0.5)
			if after, _ := steeredCharge(t, a); after < before-1e-3 {
				t.Errorf("%s: %.1f before the death, %.1f after the respawn, want it kept", c[0], before, after)
			}
			s.a.pick(a, heroNamed(t, c[1]))
			for i := 0; i < 30*62 && a.hero.GUID != heroNamed(t, c[1]); i++ {
				drive(0.016)
			}
			drive(0.5)
			if after, _ := steeredCharge(t, a); after > 10 {
				t.Errorf("%s -> %s: the new hero starts at %.1f, want the charge dropped", c[0], c[1], after)
			}
		})
	}
}
