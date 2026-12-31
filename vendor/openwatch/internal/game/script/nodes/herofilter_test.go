// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"reflect"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// filterWorld keeps the hero filters its states set (nodes.HeroFilterWorld).
type filterWorld struct {
	runtime.BaseWorld
	filters heroselect.Filters
	entity  uint32
}

func (w *filterWorld) SetHeroFilter(entity uint32, key *runtime.State, f *heroselect.Filter) {
	w.entity = entity
	w.filters.Set(key, f)
}

// Catches: the Practice Range's "Filter categories" (STUStatescriptStateHeroSelect, 0xC90 and 0x13C1) left a plain state, its lists not built
// from the variables its fields name, or the state left on
// its entity's list after its end.
func TestHeroFilterBuildsItsListsFromThePracticeRangeGraphs(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	const tracer, mercy, damage = guidname.HeroTracer, guidname.HeroMercy, 0x01C000000000084E
	for _, index := range []int{0xC90, 0x13C1} {
		g := store.Graph(index)
		if g == nil {
			t.Fatalf("graph %#x missing", index)
		}
		ran := 0
		for _, n := range g.Nodes {
			if n == nil || n.Class != heroselect.FilterClass || n.State < 0 {
				continue
			}
			ran++
			w := &filterWorld{}
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: w, Registry: nodes.New(), Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
			if err != nil {
				t.Fatalf("graph %#x: %v", index, err)
			}
			c.RunFrame(0, nil)
			set := func(field string, v expr.Value) {
				target, ok := expr.Dynamic(n.Fields[field])
				if !ok {
					t.Fatalf("graph %#x n%d: %s is no variable: %v", index, n.Pos, field, n.Fields[field])
				}
				inst.FindVar(target.Scope, target.ID, true).SetBase(v)
			}
			set(heroselect.FieldBlock, expr.Array{expr.Asset{GUID: tracer}, expr.Asset{GUID: mercy}, expr.Asset{GUID: tracer}})
			set(heroselect.FieldBlockCount, 2)
			set(heroselect.FieldBlockCategories, expr.Array{expr.Asset{GUID: damage}})
			s := inst.State(n.State)
			if !s.Active {
				s.Begin(0)
			}
			c.RunFrame(1, nil)
			c.RunFrame(2, nil)
			if w.filters.Len() != 1 || w.entity != victim {
				t.Fatalf("graph %#x n%d: %d filters for entity %d, want 1 for %d", index, n.Pos, w.filters.Len(), w.entity, victim)
			}
			if allowed, decided := w.filters.Decide(tracer, 0x01C0000000000850); !decided || allowed {
				t.Fatalf("graph %#x n%d: tracer (twice in v10476, count 2) allowed=%v decided=%v", index, n.Pos, allowed, decided)
			}
			if allowed, decided := w.filters.Decide(mercy, 0x01C0000000000851); decided {
				t.Fatalf("graph %#x n%d: mercy (once) decided (allowed=%v)", index, n.Pos, allowed)
			}
			if allowed, decided := w.filters.Decide(mercy, damage); !decided || allowed {
				t.Fatalf("graph %#x n%d: a damage hero not refused by CategoryBlacklist (allowed=%v decided=%v)", index, n.Pos, allowed, decided)
			}
			s.End(false)
			if w.filters.Len() != 0 {
				t.Fatalf("graph %#x n%d: %d filters after the end", index, n.Pos, w.filters.Len())
			}
		}
		if ran == 0 {
			t.Fatalf("graph %#x: no %s state", index, heroselect.FilterClass)
		}
	}
}

// Catches: KeepRepeated keeping ids seen fewer than n times, dropping copies of one seen n times, or cutting at n <= 1.
func TestHeroFilterKeepRepeated(t *testing.T) {
	t.Parallel()
	if got := heroselect.KeepRepeated([]uint64{1, 2, 1, 3, 2, 1}, 2); !reflect.DeepEqual(got, []uint64{1, 2, 1, 1, 2}) {
		t.Fatalf("n=2: %v", got)
	}
	if got := heroselect.KeepRepeated([]uint64{1, 2, 1, 3, 2, 1}, 3); !reflect.DeepEqual(got, []uint64{1, 1, 1}) {
		t.Fatalf("n=3: %v", got)
	}
	if got := heroselect.KeepRepeated([]uint64{4, 5}, 1); !reflect.DeepEqual(got, []uint64{4, 5}) {
		t.Fatalf("n=1: %v", got)
	}
}
