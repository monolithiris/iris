// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/world"
)

// poolsArena is an arena of one made entity with health, armour and shields of its own, whose packages are credited to one
// shooter (AuthoredShooter).
type poolsArena struct {
	madeArena
	pools   [3]float64
	shooter Combatant
	unit    bool
}

func (a poolsArena) Combatants() []Combatant { return nil }
func (a poolsArena) Ghosts() []observers.Body {
	return []observers.Body{pooledPet{madePet{a.made.Entity}, a.pools}}
}
func (a poolsArena) AuthoredShooter(uint32) (Combatant, bool) {
	return a.shooter, true
}

func (a poolsArena) UnitController(body uint32) (uint32, bool) {
	return body + 1, a.unit && body == a.made.Entity
}

// pooledPet is a made entity with the three pools given.
type pooledPet struct {
	madePet
	pools [3]float64
}

// The Tesla Cannon's graph applies damage through ModifyHealth (0x00FE n74), which takes a separate path from
// ray or projectile hits against made units. The score receives only the damage dealt to the made unit.
func TestTeslaDamageToAMadeUnitCountsAsHeroDamage(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	const victim = 9
	for _, tc := range []struct {
		name string
		unit bool
		want float64
	}{
		{"unit", true, 25},
		{"pool object", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shooter := phasePackagePlayer{newTold(0, 0x101), 0}
			s := modifyHealthStateOf(t, store, 0xFE, 161, shooter.Body())
			s.Inst.FindVar(expr.InstanceScope, 18451, true).SetBase(expr.F32(50))
			arena := poolsArena{madeArena: madeArena{made: Target{Entity: victim, Team: 1, Pet: true}},
				pools: [3]float64{25, 0, 0}, shooter: shooter, unit: tc.unit}
			c := &Combat{cfg: Config{Arena: arena, NoMods: true}, vitals: map[uint32]*Vitals{}}
			c.Modify(s, data.Obj(s.Field("m_modifyHealth")), victim, 1)
			if v := c.vitals[victim]; v == nil || v.Total() != 0 || v.Killer != shooter.Body() {
				t.Fatalf("the package did not deal the killing hit: %+v", v)
			}
			if got := shooter.Stats().Value(guidname.StatHeroDamage); got != tc.want {
				t.Errorf("HeroDamage is %v, want %v", got, tc.want)
			}
		})
	}
}

func (p pooledPet) PetPools() ([3]float64, bool) { return p.pools, true }

// modifyHealthState is the ModifyHealth state of a graph with an authored unique id, made in a component of the entity.
func modifyHealthStateOf(t *testing.T, store *graph.Store, id, uid int, entity uint32) *runtime.State {
	t.Helper()
	g := store.Graph(id)
	if g == nil {
		t.Fatalf("no graph %04X", id)
	}
	comp := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: entity, World: &runtime.BaseWorld{},
		Registry: nodes.New(), Graphs: store})
	inst, err := comp.Create(g, runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range g.Nodes {
		if n.UID == uid && n.Class == "STUStatescriptStateModifyHealth" {
			return inst.State(n.State)
		}
	}
	t.Fatalf("graph %04X has no ModifyHealth state of uid %d", id, uid)
	return nil
}

// Catches: a ModifyHealth whose pool flags name the shields alone reaching health and armour, or one that names all three
// stopping at the shields. Graph 0x0B32 branches on the barrier tag: uid 150 (amount 10000, m_affectsShields 1,
// m_affectsArmor 0, m_affectsHealth 0, tags 0x25A, 0x2DA6, 0x2910) and uid 107 (amount 10000, all three set). The
// selector is the state's three flags (StateModifyHealth +0x118 / +0x120 / +0x128), not the package's tags; the same flags
// stand on unit graphs (0x13C3's shields-only drain on the bodies of 0x1EBD).
func TestAModifyHealthTakesOnlyThePoolsItsFlagsName(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	for _, tc := range []struct {
		name string
		uid  int
		want [3]float64 // health, armour, shields left
	}{
		{"shields only (0x0B32 uid 150)", 150, [3]float64{200, 100, 0}},
		{"every pool (0x0B32 uid 107)", 107, [3]float64{0, 0, 0}},
	} {
		s := modifyHealthStateOf(t, store, 0x0B32, tc.uid, 0x50)
		made := Target{Entity: 9, Team: 1, Pet: true}
		shooter := newTold(0, 0x101)
		arena := poolsArena{madeArena: madeArena{made: made}, pools: [3]float64{200, 100, 75}, shooter: shooter}
		c := &Combat{cfg: Config{Arena: arena, NoMods: true}, vitals: map[uint32]*Vitals{}, history: map[uint32][]historyEntry{}}
		modify, _ := s.Field("m_modifyHealth").(map[string]any)
		c.Modify(s, modify, 9, 1)
		v := c.vitals[9]
		if v == nil {
			t.Fatalf("%s: the made entity was given nothing", tc.name)
		}
		got := [3]float64{v.Now[world.HealthPool], v.Now[world.ArmourPool], v.Now[world.ShieldsPool]}
		if got != tc.want {
			t.Errorf("%s: health, armour, shields %v after the package, want %v", tc.name, got, tc.want)
		}
	}
}
