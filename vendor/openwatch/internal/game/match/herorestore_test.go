// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"errors"
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/gamehost"
)

// Catches: the heal test command (player.heal) must raise the account's own hero to the asked share of its pools by a heal,
// give nothing to pools already above it, refuse a share past 1 and a dead hero.
func TestAHealCommandRaisesTheOwnHeroToTheShare(t *testing.T) {
	t.Parallel()
	a, p := botPressBench(t)
	if _, err := a.m.HurtBots(p, gamehost.BotWhich{Team: gamehost.WhichSelf}, 0.25); err != nil {
		t.Fatalf("hurt me: %v", err)
	}
	v := a.m.combat.Vitals(p.Body())
	half, err := a.m.HealPlayer(p, 0.5)
	if err != nil || half.Given <= 0 || math.Abs(v.Total()-v.MostTotal()/2) > 0.01 || half.Total != v.Total() {
		t.Fatalf("heal to half: %+v, %v; pools %v of %v", half, err, v.Now, v.Most)
	}
	if again, err := a.m.HealPlayer(p, 0.3); err != nil || again.Given != 0 || again.Total != half.Total {
		t.Fatalf("heal to 0.3 above it: %+v, %v; want nothing given", again, err)
	}
	full, err := a.m.HealPlayer(p, 1)
	if err != nil || v.Total() != v.MostTotal() || full.Most != v.MostTotal() {
		t.Fatalf("heal to full: %+v, %v; pools %v of %v", full, err, v.Now, v.Most)
	}
	if _, err := a.m.HealPlayer(p, 1.5); !errors.Is(err, gamehost.ErrShare) {
		t.Fatalf("share 1.5: %v, want ErrShare", err)
	}
	if _, err := a.m.HurtBots(p, gamehost.BotWhich{Team: gamehost.WhichSelf}, 0); err != nil || !a.m.combat.IsDead(p) {
		t.Fatalf("kill me: %v", err)
	}
	if _, err := a.m.HealPlayer(p, 1); !errors.Is(err, gamehost.ErrDead) {
		t.Fatalf("heal the dead: %v, want ErrDead", err)
	}
}

// Catches: the cooldown test command (player.cooldown) must end a running ability cooldown the way Set Ability Cooldown does,
// so the ability starts again at once, and refuse a button the hero has no ability on.
func TestACooldownCommandMakesTheAbilityReadyAgain(t *testing.T) {
	t.Parallel()
	s, a, foe := pair(t, heroGUID(t, testDeps(t), "Tracer"), [3]float64{0, 0, 30})
	const recall = 36 // E, logical button Ability2
	left := func() float64 {
		for _, inst := range a.bodyScript.Comp.Instances() {
			for _, st := range inst.States() {
				if ab, ok := st.H.(*nodes.Ability); ok && st.Active && ab.StartButton() == recall {
					return expr.Float(ab.Output(0))
				}
			}
		}
		return 0
	}
	cast := func() {
		s.drive(0.05, actor{a, steady(input{held: true, buttons: btnAbility2})}, actor{foe, steady(input{})})
		s.drive(2, actor{a, steady(input{})}, actor{foe, steady(input{})})
	}
	s.drive(0.5, actor{a, steady(input{})}, actor{foe, steady(input{})})
	cast()
	if left() <= 0 {
		t.Fatal("Recall left no cooldown running")
	}
	got, err := s.a.m.ClearCooldowns(a, recall)
	if err != nil || len(got.Cleared) != 1 || got.Cleared[0] != recall {
		t.Fatalf("clear E: %+v, %v; want [%d]", got, err, recall)
	}
	s.drive(0.1, actor{a, steady(input{})}, actor{foe, steady(input{})})
	if l := left(); l != 0 {
		t.Fatalf("after the clear: %.2f s left, want 0", l)
	}
	cast()
	if left() <= 0 {
		t.Fatal("Recall did not start again after the clear")
	}
	if all, err := s.a.m.ClearCooldowns(a, 0); err != nil || len(all.Cleared) == 0 {
		t.Fatalf("clear all: %+v, %v", all, err)
	}
	if _, err := s.a.m.ClearCooldowns(a, 0x99); !errors.Is(err, gamehost.ErrNoAbility) {
		t.Fatalf("button 0x99: %v, want ErrNoAbility", err)
	}
}

// Catches: the cooldown command's button words must name the logical buttons the ability states start on (driver edgeBits).
func TestTheCooldownCommandReadsItsButton(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]int{"": 0, "all": 0, "LMB": 20, "rmb": 29, "shift": 35, "e": 36, "q": 37, "0x24": 36, "35": 35} {
		if got, err := gamehost.ParseAbilityButton(text); err != nil || got != want {
			t.Errorf("ParseAbilityButton(%q) = %d, %v; want %d", text, got, err, want)
		}
	}
	for _, text := range []string{"x", "0", "-1"} {
		if _, err := gamehost.ParseAbilityButton(text); err == nil {
			t.Errorf("ParseAbilityButton(%q): no error", text)
		}
	}
}

// Catches: player.heal with a bot (heal ACCOUNT SHARE allies) must raise every living ally bot it picks to the share by a heal,
// leave the enemy bots and the pools above the share as they are, and skip a dead bot; bot.hurt only lowers, so before this
// the allies of a mission's hold could not be kept alive.
func TestAHealCommandRaisesTheAllyBotsToTheShare(t *testing.T) {
	t.Parallel()
	a, p := botPressBench(t)
	first := spawnTestBot(t, a, p, "Mercy", gamehost.BotSelf)
	second := spawnTestBot(t, a, p, "Soldier: 76", gamehost.BotSelf)
	enemy := spawnTestBot(t, a, p, "Reinhardt", gamehost.BotEnemy)
	allies := gamehost.BotWhich{Team: gamehost.WhichAlly, All: true}
	if _, err := a.m.HurtBots(p, gamehost.BotWhich{All: true}, 0.25); err != nil {
		t.Fatalf("hurt all: %v", err)
	}
	healed, err := a.m.HealBots(p, allies, 0.75)
	if err != nil || len(healed) != 2 {
		t.Fatalf("heal allies: %+v, %v; want both", healed, err)
	}
	for _, b := range []*Player{first, second} {
		if v := a.m.combat.Vitals(b.Body()); v == nil || math.Abs(v.Total()-v.MostTotal()*0.75) > 0.01 {
			t.Fatalf("%s pools %v of %v, want three quarters", b.Describe(), v.Now, v.Most)
		}
	}
	if v := a.m.combat.Vitals(enemy.Body()); v == nil || math.Abs(v.Total()-v.MostTotal()/4) > 0.01 {
		t.Fatalf("enemy %s pools %v of %v, want the quarter it was left at", enemy.Describe(), v.Now, v.Most)
	}
	v := a.m.combat.Vitals(first.Body())
	before := v.Total()
	if again, err := a.m.HealBots(p, gamehost.BotWhich{Entity: uint32(first.entity)}, 0.5); err != nil || len(again) != 1 || v.Total() != before {
		t.Fatalf("heal to 0.5 above it: %+v, %v, pools %.1f from %.1f; want nothing given", again, err, v.Total(), before)
	}
	if _, err := a.m.HurtBots(p, gamehost.BotWhich{Entity: uint32(first.entity)}, 0); err != nil || !a.m.combat.IsDead(first) {
		t.Fatalf("kill the Mercy bot: %v", err)
	}
	if healed, err := a.m.HealBots(p, allies, 1); err != nil || len(healed) != 1 || healed[0].Entity == uint32(first.entity) {
		t.Fatalf("heal allies with one dead: %+v, %v; want the living one only", healed, err)
	}
	if _, err := a.m.HealBots(p, allies, 1.5); !errors.Is(err, gamehost.ErrShare) {
		t.Fatalf("share 1.5: %v, want ErrShare", err)
	}
}
