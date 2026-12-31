// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroes"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// Echo's Duplicate asks STUConfigVarIsHeroPlayable of the copied hero on her body (0x19EB n127, m_controller #2815, m_hero
// #940): true takes n51, which sends 0x80D with the hero; false takes n128, which sends 0x32F4 in its place. The body's world
// answers it for a hero of every role on a card with no role queue, and for a hero of another role than a role queue's too
// (a copy is of any role), where the controller's CanUse refuses it. Catches: the class unanswered outside the controller's
// world (null, n128 every time), or answered with the role test.
func TestEchosBodyAnswersIsHeroPlayableForACopyOfAnyRole(t *testing.T) {
	t.Parallel()
	a := newBench(t, practice([2]int{1, 0}))
	p := a.join(1, "blue", 0)
	a.spawn(p)
	a.pickBody(p, guidname.HeroEcho)
	var inst *runtime.Instance
	for _, i := range p.bodyScript.Comp.Instances() {
		inst = i
		break
	}
	if inst == nil {
		t.Fatal("Echo's body runs no graph")
	}
	playable := func(hero uint64) expr.Value {
		return inst.Evaluate(expr.Config{"$": stuname.STUConfigVarIsHeroPlayable, "m_controller": expr.Entity{ID: p.entity},
			"m_hero": expr.Asset{GUID: hero}}, nil)
	}
	roles := map[int]uint64{}
	for _, h := range a.m.deps.Heroes.All() {
		if r := heroes.RoleNumber(h.Role); r != 0 && roles[r] == 0 && h.GUID != guidname.HeroEcho {
			roles[r] = h.GUID
		}
	}
	if len(roles) != 3 {
		t.Fatalf("heroes of %d roles, want 3", len(roles))
	}
	for role, hero := range roles {
		if v := playable(hero); v != true {
			t.Errorf("no role queue: IsHeroPlayable of %X (role %d) on Echo's body = %v, want true", hero, role, v)
		}
	}
	p.role = 1 // a damage player's role queue: a tank is not hers to pick, but hers to copy
	tank := roles[2]
	if (controllerFacts{a.m}).CanUse(p.entity, tank) {
		t.Fatalf("the controller's CanUse lets a damage player pick the tank %X", tank)
	}
	if v := playable(tank); v != true {
		t.Errorf("damage role queue: IsHeroPlayable of the tank %X on Echo's body = %v, want true", tank, v)
	}
}
