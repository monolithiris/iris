// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// targetWorld keeps the targets it is asked to give packages to.
type targetWorld struct {
	runtime.BaseWorld
	given []uint32
}

func (w *targetWorld) ModifyPackage(_ *runtime.State, _ map[string]any, target uint32, _ float64) {
	w.given = append(w.given, target)
}

func (w *targetWorld) ModifiesPackages() bool { return true }

// A ModifyHealth with no period that stays on gives its package each time an entity joins its variable. Swift Strike
// (0x1DB n12) stays on for the body's life and empties its list at each dash (n67, n72). Catches: an entity hit only
// once per activation, or an entity hit again while it stays in the list.
func TestAModifyHealthGivesAgainToAnEntityThatRejoinsItsVariable(t *testing.T) {
	t.Parallel()
	w := &targetWorld{}
	c, inst := rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateModifyHealth", `, "m_healthPoolOwner": `+dynamicVar(20)+
			`, "m_modifyHealth": {"$": "STUStatescriptModifyHealth"}`))
	inst.State(0).Begin(0)
	frame := 0
	step := func(list ...uint32) {
		items := expr.Array{}
		for _, id := range list {
			items = append(items, expr.Entity{ID: id})
		}
		writeVar(inst, 20, items)
		frame++
		c.RunFrame(frame, nil)
		frame++
		c.RunFrame(frame, nil)
	}
	step(victim)            // first dash: the victim joins
	step(victim)            // still in the list: no second hit
	step(victim, bystander) // the bystander joins
	step()                  // the list is emptied at the dash's end
	step(victim)            // next dash: the victim joins again
	if !inst.State(0).Active {
		t.Fatal("the state ended")
	}
	want := []uint32{victim, bystander, victim}
	if !slices.Equal(w.given, want) {
		t.Fatalf("given %x, want %x", w.given, want)
	}
}
