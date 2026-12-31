// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
)

// Catches: Sympathy Gains healing by a server reach (20 m) and splitting the damage among the units near the one struck. The
// card's graph is the units' 0x2535: the struck unit broadcasts 0x1801 with the damage times the mode's #35799 (1.0, 0x100B
// n340), with no radius (n82), and every other unit heals itself by twice what it has gathered (n61, n62: #11807 x 2). A unit
// 30 m away is healed by twice the hit.
func TestRetributionsSympathyGainsHealsEveryOtherUnitTwiceTheDamage(t *testing.T) {
	a, p := retributionBench(t, guidname.CardSympathyGains)
	units := a.runToFight()
	struck, other := units[0], units[1]
	far := a.unitFeet(struck)
	far[0] += 30
	a.m.putSpawned(other, far, 0)
	v := a.m.combat.VitalsAt(other.ID)
	v.Now[0] = v.Most[0] - 150
	before := v.Now[0]
	const dealt = 30.0
	apart := across(a.unitFeet(struck), a.unitFeet(other))
	struckVitals := a.m.combat.VitalsAt(struck.ID)
	struckBefore := struckVitals.Total()
	hit := a.m.combat.Explode(p, combat.Vec(a.unitFeet(struck)), func(d float64) float64 {
		if d <= 0.5 {
			return dealt
		}
		return 0
	}, 0.5)
	if got := struckBefore - struckVitals.Total(); hit != 1 || got != dealt {
		t.Fatalf("the blast hit %d units and dealt %v to the struck unit, want 1 hit for %v", hit, got, dealt)
	}
	a.run(0.5)
	if got := v.Now[0] - before; got != 2*dealt {
		t.Fatalf("the unit %.0f m away healed %v, want %v", apart, got, 2*dealt)
	}
}

// Catches: Surgical Strike as a server rule on the amount of every hit (no damage but a critical one's, splash and abilities
// included) instead of the client's filter on a volley's hit (combat.onlyCriticalsCode): the units' 0x2535 hands the engine
// 0x255B (n10 on #28295 -> n9), and a ray that strikes a region whose multiplier is 1 strikes no one. Cassidy's shot at a
// unit's body takes nothing (70 on the All Heroes card), and a blast hurts it.
func TestRetributionsSurgicalStrikeFiltersTheShotsThatAreNotCritical(t *testing.T) {
	for _, c := range []struct {
		card uint64
		want float64
	}{{guidname.CardRetributionAllHeroesNormal, 70}, {guidname.CardSurgicalStrike, 0}} {
		if took := shotAtUnitsBody(t, c.card); took != c.want {
			t.Errorf("card %X: a shot at the unit's body took %v, want %v", c.card, took, c.want)
		}
	}
	a, p := retributionBench(t, guidname.CardSurgicalStrike)
	u := a.runToFight(guidname.HeroTrooper)[0]
	v := a.m.combat.VitalsAt(u.ID)
	before := v.Total()
	a.m.combat.Explode(p, combat.Vec(a.unitFeet(u)), func(d float64) float64 {
		if d <= 0.5 {
			return 30
		}
		return 0
	}, 0.5)
	if took := before - v.Total(); took != 30 {
		t.Errorf("a blast took %v of the unit's health, want 30", took)
	}
}

// shotAtUnitsBody is how much health one shot of Cassidy's takes from a Trooper about 7 m ahead of him, aimed 1 m over its
// feet.
func shotAtUnitsBody(t *testing.T, card uint64) float64 {
	a, p := retributionBench(t, card)
	a.pick(p, guidname.HeroCassidy)
	u := a.runToFight(guidname.HeroTrooper)[0]
	_ = a.m.Teleport(p, a.unitFeet(u))
	a.play(p, 0, 0.2)
	here := p.mover.Position
	a.m.putSpawned(u, [3]float64{here[0], here[1], here[2] + 8}, 180)
	a.run(0.3)
	const turn = 65536 / (2 * math.Pi) // command units a radian
	feet := a.unitFeet(u)
	dx, dz := feet[0]-p.feet()[0], feet[2]-p.feet()[2]
	rise := feet[1] + 1 - (p.feet()[1] + 1.55)
	yaw, pitch := int(math.Atan2(dx, dz)*turn), int(-math.Atan2(rise, math.Hypot(dx, dz))*turn)
	v := a.m.combat.VitalsAt(u.ID)
	before := v.Total()
	p.TakeCommands([]commands.Command{{Frame: p.lastCommand.Frame + 1, Buttons: btnPrimary, Yaw: yaw, Pitch: pitch, Subframe: commands.NoSubframe}})
	a.run(0.016)
	a.play(p, 0, 0.2)
	return before - v.Total()
}

// Catches: Close Quarters as a server reach (a living player within 8 m, across) instead of its graphs: each player's body
// script 0xF45 plays 0x254B on the player and on his pets (n168 on #28773 -> n167, n170 -> n171), whose 4 m search with no
// line of sight (n2) stacks the unit's #28869 (n1 -> n6), and the unit's 0x2535 holds it invincible while #28869 is false (n5
// -> n20). A unit with a player 2 m away takes a blast, one with the player 6 m away takes none, and one whose #28869 a pet's
// search holds (written here as 0x254B's n6 writes it) takes it with no player near.
func TestRetributionsCloseQuartersIsThePlayersFourMetreSearch(t *testing.T) {
	blast := func(a *bench, p *Player, u *entities.Entity) float64 {
		v := a.m.combat.VitalsAt(u.ID)
		before := v.Total()
		a.m.combat.Explode(p, combat.Vec(a.unitFeet(u)), func(d float64) float64 {
			if d <= 0.5 {
				return 30
			}
			return 0
		}, 0.5)
		return before - v.Total()
	}
	for _, c := range []struct {
		apart float64
		want  float64
	}{{2, 30}, {6, 0}} {
		a, p := retributionBench(t, guidname.CardCloseQuarters)
		u := a.runToFight(guidname.HeroTrooper)[0]
		at := a.unitFeet(u)
		at[0] += c.apart
		_ = a.m.Teleport(p, at)
		a.play(p, 0, 0.5)
		if took := blast(a, p, u); took != c.want {
			t.Errorf("the player %.1f m from the unit: a blast took %v, want %v", across(p.feet(), a.unitFeet(u)), took, c.want)
		}
	}
	a, p := retributionBench(t, guidname.CardCloseQuarters)
	u := a.runToFight(guidname.HeroTrooper)[0]
	u.Script().Comp.Set(closeQuartersFound, true)
	a.run(0.1)
	if took := blast(a, p, u); across(p.feet(), a.unitFeet(u)) <= 8 || took != 30 {
		t.Errorf("the unit a pet found, the player %.1f m away: a blast took %v, want 30", across(p.feet(), a.unitFeet(u)), took)
	}
}

// closeQuartersFound is #28869, the unit's flag that a player's or a pet's 0x254B found it.
const closeQuartersFound = 28869
