// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package heroselect

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// roleFacts answers RoleOf from a table and nothing else.
type roleFacts struct{ roles map[uint64]uint64 }

func (roleFacts) HeroOf(uint32) uint64                         { return 0 }
func (roleFacts) InSpawnRoom(uint32) bool                      { return false }
func (roleFacts) Shown(uint32) bool                            { return false }
func (roleFacts) CanUse(uint32, uint64) bool                   { return false }
func (roleFacts) UsableHeroes(uint32) []uint64                 { return nil }
func (roleFacts) AppearanceOf(uint32, uint64) (uint64, uint64) { return 0, 0 }
func (f roleFacts) RoleOf(hero uint64) uint64                  { return f.roles[hero] }

func answerInstance() *runtime.Instance {
	return &runtime.Instance{Comp: runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0xA0000100})}
}

// TestHeroRoleAnswersTheRoleCategoryAsStock: STUConfigVarGetHeroCategory writes the hero's +0x58 role id, and id 0 for a value
// that is no hero, succeeding either way.
func TestHeroRoleAnswersTheRoleCategoryAsStock(t *testing.T) {
	const hero, damage = guidname.HeroReaper, guidname.IdentifierDamage
	a := Answers{Facts: roleFacts{roles: map[uint64]uint64{hero: damage}}}
	inst := answerInstance()
	for _, field := range []string{"m_hero"} {
		v, ok := a.Native(expr.Config{"$": classHeroRole, field: expr.Asset{GUID: hero}}, inst)
		if !ok || v != (expr.Asset{GUID: damage}) {
			t.Fatalf("%s: role of the hero = %v, %v; want the damage category", field, v, ok)
		}
	}
	v, ok := a.Native(expr.Config{"$": classHeroRole}, inst)
	if !ok || v != (expr.Asset{}) {
		t.Fatalf("no hero = %v, %v; want asset 0, answered", v, ok)
	}
}

// TestSkinPairAnswersNone covers a selection without an authored weapon asset.
func TestSkinPairAnswersNone(t *testing.T) {
	inst := answerInstance()
	v, ok := Answers{Facts: roleFacts{}}.Native(expr.Config{"$": classSkinPair}, inst)
	if !ok || v != nil || !inst.AnsweredNone() {
		t.Fatalf("skin pair = %v, %v (answered none %v); want none, answered", v, ok, inst.AnsweredNone())
	}
	if _, ok := (Answers{Facts: roleFacts{}}).Native(expr.Config{"$": stuname.STUConfigVarIsProbe}, inst); ok {
		t.Fatal(stuname.STUConfigVarIsProbe + " is not this world's")
	}
}
