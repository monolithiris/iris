// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// rulesWorld is a world whose ruleset knows Competitive Rules.
type rulesWorld struct{ BaseWorld }

func (rulesWorld) Ruleset(key int) expr.Value {
	if key == competitiveRules {
		return true
	}
	return nil
}

// TestBaseWorldServerOnlyClasses: the fieldless server-only conditions answer the same in every world (81A9AB10 true,
// A89D860A the client's false), and Competitive Rules (BEDA850F) comes from the ruleset of the world that runs the graph.
func TestBaseWorldServerOnlyClasses(t *testing.T) {
	w := &BaseWorld{}
	if v := w.Native(expr.Config{"$": ServerClass}, nil); v != true {
		t.Fatalf(stuname.STUConfigVarAllPlayersLoadedMap+" = %v, want true", v)
	}
	if v := w.Native(expr.Config{"$": HeroSelectHeldClass}, nil); v != false {
		t.Fatalf(stuname.STUConfigVarIsProbe+" = %v, want false", v)
	}
	inst := &Instance{Comp: &Component{World: &rulesWorld{}}}
	if v := w.Native(expr.Config{"$": CompetitiveClass}, inst); v != true {
		t.Fatalf(stuname.STUConfigVarUseRankedRules+" = %v, want the running world's ruleset value true", v)
	}
}

// Catches: GetGameMode (STUConfigVarGetGameMode) read as null outside a player's body world (map objects 0x0BF9, cn3 census 13 reads):
// every world answers the match's mode; a world with no mode answers none.
func TestBaseWorldAnswersTheGameMode(t *testing.T) {
	t.Parallel()
	w := &BaseWorld{Mode: guidname.ModeHybrid}
	if v := w.Native(expr.Config{"$": GameModeClass}, nil); v != (expr.Asset{GUID: guidname.ModeHybrid}) {
		t.Fatalf(stuname.STUConfigVarGetGameMode+" = %v, want the mode asset", v)
	}
	if v := (&BaseWorld{}).Native(expr.Config{"$": GameModeClass}, nil); v != nil {
		t.Fatalf(stuname.STUConfigVarGetGameMode+" with no mode = %v, want none", v)
	}
}

type filterFactWorld struct {
	BaseWorld
	held map[uint32]bool
}

func (w *filterFactWorld) Fact(class string, entity uint32, cfg expr.Config, inst *Instance) (expr.Value, bool) {
	if class == expr.FilterClass {
		return true, true
	}
	return nil, false
}

func (w *filterFactWorld) OwnerHolds(entity uint32) bool { return w.held[entity] }

// Catches: condition-free STUConfigVarGetEntityPassesFilter on an entity the owner's client holds being treated as
// server-only (withholding 0xF76 n203 on barriers), or a filter WITH m_condition being wrongly trusted client-side.
func TestFilterFactTrustsConditionFreeHeldEntityOnly(t *testing.T) {
	t.Parallel()
	const target uint32 = 0xA0000123
	w := &filterFactWorld{held: map[uint32]bool{target: true}}
	comp := &Component{Entity: 0xA0000001, World: w}
	inst := &Instance{Comp: comp}
	s := &State{Inst: inst}
	ctx := &InstanceContext{inst: inst, watcher: s}

	// Condition-free filter on an entity the owner holds: keyed with HeldSuffix (trusted by client).
	plain := expr.Config{"$": expr.FilterClass, "m_filter": expr.Config{"m_acceptBitmask": 1}}
	if v, ok := ctx.Fact(expr.FilterClass, target, plain); !ok || v != true {
		t.Fatalf("plain filter returned (%v, %v), want (true, true)", v, ok)
	}
	if !s.Polled || !s.Natives[expr.FilterClass+HeldSuffix] {
		t.Errorf("plain held filter Natives = %v, want %s", s.Natives, expr.FilterClass+HeldSuffix)
	}

	// Filter with m_condition must remain un-trusted (no HeldSuffix).
	s2 := &State{Inst: inst}
	ctx2 := &InstanceContext{inst: inst, watcher: s2}
	withCond := expr.Config{"$": expr.FilterClass, "m_filter": expr.Config{
		"m_acceptBitmask": 1,
		"m_condition":     expr.Config{"$": "STUConfigVarBool", "m_value": true},
	}}
	if _, ok := ctx2.Fact(expr.FilterClass, target, withCond); !ok {
		t.Fatal("conditional filter returned !ok")
	}
	if len(s2.Natives) == 0 || s2.Natives[expr.FilterClass+HeldSuffix] {
		t.Errorf("conditional filter Natives = %v, must not be marked %s", s2.Natives, expr.FilterClass+HeldSuffix)
	}

	// Condition-free filter on an entity the owner does NOT hold must not get HeldSuffix.
	s3 := &State{Inst: inst}
	ctx3 := &InstanceContext{inst: inst, watcher: s3}
	if _, ok := ctx3.Fact(expr.FilterClass, 0xA0000999, plain); !ok {
		t.Fatal("unheld filter returned !ok")
	}
	if len(s3.Natives) == 0 || s3.Natives[expr.FilterClass+HeldSuffix] {
		t.Errorf("unheld filter Natives = %v, must not be marked %s", s3.Natives, expr.FilterClass+HeldSuffix)
	}
}
