// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// The constant evaluators answer in every world (runtime.BaseWorld): STUConfigVarIsGameModeLegacy false and STUConfigVarIsInternalBuild
// false; and STUConfigVarDoesEntityHaveTag answers false for an entity the
// match does not know, as stock writes false when its world lookup fails. Before, all three were
// "the server has no answer" on hero bodies, map objects and training bots (2026-10-28 logs: 45, 18 and 559 scripts).
//
// Catches: a gate on these classes stays shut on the server while the client takes it.
// Oracle:.
func TestConstantAndAbsentEntityAnswers(t *testing.T) {
	f := loadFixture(t)
	const known, stranger = 0xA0000202, 0xA0000299
	for _, hero := range []uint64{guidname.HeroSoldier76, guidname.HeroReaper, guidname.HeroTracer} {
		b := f.body(t, hero, entityID, start, func(cfg *driver.Config) {
			cfg.Wire = func(b *driver.BodyScript) {
				b.World.FilterFacts = func(e uint32) (driver.EntityFacts, bool) {
					return driver.EntityFacts{Tags: []uint64{guidname.TagPilotedPet}}, e == known
				}
			}
		})
		inst := b.Comp.Instances()[0]
		for _, class := range []string{stuname.STUConfigVarIsGameModeLegacy, stuname.STUConfigVarIsInternalBuild} {
			if got := b.World.Native(expr.Config{"$": class}, inst); got != false {
				t.Errorf("hero %X: %s = %v, want false", hero, class, got)
			}
		}
		tag := func(e uint32) expr.Value {
			return b.World.Native(expr.Config{"$": stuname.STUConfigVarDoesEntityHaveTag, "m_entity": expr.Entity{ID: e}, stuname.M_tagToMatch: "0x0D60000000000069"}, inst)
		}
		if got := tag(known); got != true {
			t.Errorf("hero %X: known entity's tag = %v, want true", hero, got)
		}
		if got := tag(stranger); got != false {
			t.Errorf("hero %X: absent entity's tag = %v, want false", hero, got)
		}
		if got := tag(expr.InvalidEntity); got != false {
			t.Errorf("hero %X: null entity's tag = %v, want false", hero, got)
		}
	}
}

// STUConfigVarIsEntityInvisible {m_entity, m_viewer} (graph 0x0176's target filter: !hidden(candidate, self)) is "m_entity is hidden from
// m_viewer" by its Set Invisible states: a world that knows the candidate holds none answers false,
// one that does not know keeps null; without HiddenFrom it was null on every body and training bot (590 scripts).
//
// Catches: a target filter that skips every candidate on the server while the client tracks them.
// Oracle:.
func TestHiddenFromAsksTheCandidatesInvisibleStates(t *testing.T) {
	f := loadFixture(t)
	const plain, concealed = 0xC0001000, 0xA0000202
	for _, hero := range []uint64{guidname.HeroSoldier76, guidname.HeroReaper, guidname.HeroTracer} {
		b := f.body(t, hero, entityID, start, func(cfg *driver.Config) {
			cfg.Wire = func(b *driver.BodyScript) {
				b.World.HiddenFrom = func(a, viewer uint32) (bool, bool) { return false, a == plain && viewer == entityID }
			}
		})
		inst := b.Comp.Instances()[0]
		ask := func(a uint32) expr.Value {
			return b.World.Native(expr.Config{"$": stuname.STUConfigVarIsEntityInvisible, "m_entity": expr.Entity{ID: a},
				stuname.M_viewer: expr.Config{"$": stuname.STUConfigVarGetOwner, stuname.M_jitPtr: 0}}, inst)
		}
		if got := ask(plain); got != false {
			t.Errorf("hero %X: hidden(plain bot, self) = %v, want false", hero, got)
		}
		if got := ask(concealed); got != nil {
			t.Errorf("hero %X: hidden(concealed body, self) = %v, want unknown (nil)", hero, got)
		}
	}
}

// STUConfigVarGetAutoBalanceScalar, the slope reading the respawn time reads as the mode's 0x71A5 default (0xC8E n72 under 0xF4A), is 0.5 in a
// world without the object asks: the.rdata constant = 0.5. It was null on
// every hero body (graphs 0F4A, 0C8E).
//
// Catches: the respawn countdown's term is unknown on the server.
// Oracle:.
func TestSlopeReadingIsTheClientsDefault(t *testing.T) {
	f := loadFixture(t)
	for _, hero := range []uint64{guidname.HeroSoldier76, guidname.HeroReaper, guidname.HeroTracer} {
		b := f.body(t, hero, entityID, start)
		if got := b.World.Native(expr.Config{"$": stuname.STUConfigVarGetAutoBalanceScalar, stuname.M_jitPtr: 0}, b.Comp.Instances()[0]); got != expr.F32(0.5) {
			t.Errorf("hero %X: slope reading = %v, want 0.5", hero, got)
		}
	}
}

// STUConfigVarGetWinningTeam is -1 in a world without the object gives (world vt+0x90), the client's answer then; the
// server-only code values of 0x13C1 n504 / 0x0C90 n547 read it.
//
// Catches: the class left to Native (null) on a body.
func TestWorldObjectIndexIsMinusOneWithoutTheObject(t *testing.T) {
	f := loadFixture(t)
	b := f.body(t, guidname.HeroSoldier76, entityID, start)
	if got := b.World.Native(expr.Config{"$": "STUConfigVarGetWinningTeam"}, b.Comp.Instances()[0]); got != -1 {
		t.Errorf("world object index = %#v, want -1", got)
	}
}
