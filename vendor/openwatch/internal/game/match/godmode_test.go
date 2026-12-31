// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Catches: a lone player who cannot play a mission through (the owner's test of a mission alone). With OW174_GOD_MODE on, a
// player's hero keeps its pools whole through a strike that would kill, scripted damage and the world's kill, and is never down;
// a unit still dies of the same strike. Off, the strike kills the hero.
func TestGodModeKeepsAPlayersHeroWholeAndOnlyIt(t *testing.T) {
	for _, on := range []bool{true, false} {
		a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
		if on {
			setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
		}
		a.runToPlay()
		a.live(1, p)
		unit := unitAt(a, p, guidname.HeroTrooper, 6)
		// the strike's dealer: an enemy bot standing still (a made unit's own hits pass through its DPS family, missionScale)
		dealer, err := a.m.SpawnBot(p, guidname.HeroSoldier76, gamehost.BotOptions{Passive: true})
		if err != nil {
			t.Fatal(err)
		}
		a.live(1, p)
		_, most, _ := a.m.combat.PoolsOf(p.Body())
		feet := p.feet()
		a.m.combat.Explode(a.botPlayer(dealer.Entity), combat.Vec{feet[0], feet[1] + 1, feet[2]}, func(float64) float64 { return 5000 }, 2)
		a.live(0.5, p)
		now, _, _ := a.m.combat.PoolsOf(p.Body())
		if !on {
			if !a.m.combat.IsDead(p) {
				t.Fatalf("off: a 5000 hit leaves the hero alive at %v", now)
			}
			continue
		}
		if a.m.combat.IsDead(p) || now != most {
			t.Fatalf("on: after a 5000 hit the hero is dead %v at %v of %v", a.m.combat.IsDead(p), now, most)
		}
		a.m.combat.ScriptHealth(p.Body(), -5000)
		a.m.combat.KillByWorld(p)
		a.live(1, p)
		now, _, _ = a.m.combat.PoolsOf(p.Body())
		if a.m.combat.IsDead(p) || now != most || a.m.over() {
			t.Fatalf("on: scripted damage and the world's kill leave the hero dead %v at %v of %v (mission over %v)", a.m.combat.IsDead(p), now, most, a.m.over())
		}
		ufeet := a.unitFeet(unit)
		a.m.combat.Explode(p, combat.Vec{ufeet[0], ufeet[1] + 1, ufeet[2]}, func(float64) float64 { return 5000 }, 2)
		a.live(0.5, p)
		if !unit.Died() {
			t.Fatal("on: the unit survives a 5000 hit: god mode spared more than the player's hero")
		}
	}
}
