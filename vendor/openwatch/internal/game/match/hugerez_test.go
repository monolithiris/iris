// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

// hugeRezCriterion is Huge Rez's statescript criterion (Mercy's Resurrect graph 0x00CA n16).
const hugeRezCriterion = 0x0D80000000001C4A

// Huge Rez (criterion 0x1C4A) counts Resurrects in one life: when the cast's ChaseVar n73 ends, n52 lets the rez count only if
// the one revived (#536) did not die by its own hand: the hero's 0x0BA4 sums the damage it took by attacker (0x11 n17: n18
// its own into #12057, n19 the rest into #7252) and at the death sets the entity variable 12060 when its own share passed
// half (n24 -> n23 -> n25). Then n51 adds one to #8980, n17 waits for 6 and n15 for the playing mode (7059) before n16
// (Mercy's death, 0x3E n49, empties it). The server makes an outright kill with no killer the victim's own (combat
// killOutright), so a teammate killed that way, as the admin's bot.hurt share=0 does, is revived and never counted: the
// live round 20 rezzed 8 such bots and earned nothing. The POTG reads of the same cast (n19 STUConfigVarGetUniquePOTGID,
// n62's position) are not on the criterion's path.
func TestHugeRezCountsTeammatesAnEnemyKilledAndNotTheirOwnDeaths(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		enemy  bool
		counts bool
	}{{"killed by an enemy", true, true}, {"their own death", false, false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			deps := testDeps(t)
			game := practice([2]int{2, 1})
			library := floorLibrary(t, game)
			s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
			mercy, ally, foe := s.a.join(1, "Mercy", 0), s.a.join(2, "Ally", 0), s.a.join(3, "Foe", 1)
			s.order = append(s.order, mercy, ally, foe)
			for _, p := range s.order {
				s.a.spawn(p)
			}
			s.a.pick(mercy, heroGUID(t, deps, "Mercy"))
			s.a.pick(ally, heroGUID(t, deps, "Soldier: 76"))
			s.a.pick(foe, heroGUID(t, deps, "Soldier: 76"))
			drive := func(seconds float64, buttons int) {
				for i := 0; i < int(seconds/0.016); i++ {
					var in input
					if i < 4 {
						in.buttons = buttons
					}
					s.drive(0.016, actor{mercy, steady(in)}, actor{ally, steady(input{})}, actor{foe, steady(input{})})
				}
			}
			drive(1, 0)
			s.a.m.TakeProgress()
			var killer combat.Combatant // nil: no killer (a typed nil *Player would be one)
			if c.enemy {
				killer = foe
			}
			counted := func() int {
				if inst := instanceOf(mercy, 0xCA); inst != nil {
					if v := inst.FindVar(expr.InstanceScope, 8980, false); v != nil {
						return expr.ToInt(v.Value(), 0)
					}
				}
				return 0
			}
			for rez := 1; rez <= 6; rez++ {
				mv := mercy.mover
				ally.mover.Relocate([3]float64{mv.Position[0], mv.Position[1], mv.Position[2] + 2})
				drive(0.1, 0)
				if !s.a.m.combat.Kill(ally, killer) {
					t.Fatalf("rez %d: the ally refused the kill", rez)
				}
				drive(0.5, 0)
				drive(2.5, 0x10) // Resurrect (E) on the teammate 2 m ahead: the 1.75 s cast, then the revive
				if s.a.m.combat.IsDead(ally) {
					t.Fatalf("rez %d: the ally is still dead 2.5 s after E", rez)
				}
				want := 0
				if c.counts {
					want = rez
				}
				if got := counted(); got != want {
					t.Fatalf("after Resurrect %d Huge Rez's #8980 is %d, want %d (0x00CA n52 -> n51; 0x0BA4 n25 entity var 12060)", rez, got, want)
				}
				if _, err := s.a.m.ClearCooldowns(mercy, 0); err != nil { // the next cast without the 30 s wait
					t.Fatal(err)
				}
				drive(reviveInvincibleFor, 0) // past the revive's invincible moment (holdRevived), so the next kill lands
			}
			met := false
			for _, pr := range s.a.m.TakeProgress() {
				met = met || slices.Contains(pr.Criteria, hugeRezCriterion)
			}
			if met != c.counts {
				t.Fatalf("criterion 1C4A reported %v after six Resurrects, want %v", met, c.counts)
			}
		})
	}
}

// The admin's bot.hurt share=0 kills a teammate bot by a hero bot of the other team the account spawned, so its death is not
// its own (0x0BA4 n25 leaves 12060 off) and a Resurrect of it counts for Huge Rez; with no such bot it stays the bot's own.
// Catches: every bot killed by the test command marked self-inflicted (live round 20: 8 Resurrects, #8980 0).
func TestTheTestKillOfATeammateBotIsAnEnemyBotsWhenThereIsOne(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		enemy bool
	}{{"with an enemy bot", true}, {"without one", false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a := newBenchWith(t, practice([2]int{1, 0}), serverOnly(nil))
			a.m.bots = nil
			p := a.join(1, "Alpha", 0)
			a.spawn(p)
			a.pick(p, heroNamed(t, "Mercy"))
			for i := 0; i < 30*62 && !p.hasBody; i++ {
				a.step()
			}
			if err := a.m.Teleport(p, [3]float64{52, 1, 29}); err != nil {
				t.Fatal(err)
			}
			a.play(p, 0, 1)
			spawn := func(team gamehost.BotTeam, hero uint64, at [3]float64) *Player {
				info, err := a.m.SpawnBot(p, hero, gamehost.BotOptions{Team: team, Passive: true, Place: &gamehost.BotPlace{At: &at}})
				if err != nil {
					t.Fatal(err)
				}
				for _, b := range a.m.heroBots() {
					if b.entity == info.Entity {
						return b
					}
				}
				t.Fatal("no bot")
				return nil
			}
			friend := spawn(gamehost.BotSelf, guidname.HeroZenyatta, [3]float64{52, 1, 27})
			made := []*Player{friend}
			if c.enemy {
				made = append(made, spawn(gamehost.BotEnemy, guidname.HeroRoadhog, [3]float64{52, 1, 20}))
			}
			for i := 0; i < 10*62 && !allBodied(made); i++ {
				a.step()
			}
			if _, err := a.m.HurtBots(p, gamehost.BotWhich{Entity: uint32(friend.entity)}, 0); err != nil || !a.m.combat.IsDead(friend) {
				t.Fatalf("the teammate bot was not killed: %v", err)
			}
			a.play(p, 0, 0.2)
			own := expr.Truthy(compVar(friend.bodyScript.Comp, 12060))
			if own == c.enemy {
				t.Fatalf("the bot's 0x0BA4 12060 (its own death) is %v, want %v", own, !c.enemy)
			}
		})
	}
}
