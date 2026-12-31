// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// creditArena is an arena of the entities a heal passes through (PassArena, by entity) and of the one a modifier credits, which
// Resolve finds among the pets with its own script; nothing else.
type creditArena struct {
	Arena
	through  map[uint32]*runtime.Component
	credited madeScript
}

func (a creditArena) Combatants() []Combatant  { return nil }
func (a creditArena) Bots() []*bots.Bot        { return nil }
func (a creditArena) FreeForAll() bool         { return false }
func (a creditArena) Ghosts() []observers.Body { return []observers.Body{a.credited} }
func (a creditArena) PassedThrough(Vec, Vec, float64, uint32) []uint32 {
	return nil
}
func (a creditArena) PassComponent(entity uint32) *runtime.Component { return a.through[entity] }

// madeScript is an entity with pools and a statescript of its own.
type madeScript struct {
	entity uint32
	script *driver.BodyScript
}

func (p madeScript) Entity() uint32               { return p.entity }
func (p madeScript) Name() string                 { return "credited" }
func (p madeScript) PlayerSlot() int              { return -1 }
func (p madeScript) Script() *driver.BodyScript   { return p.script }
func (p madeScript) PetPools() ([3]float64, bool) { return [3]float64{200, 0, 0}, true }

// petWorld is a world in which every entity is a pet of master and possesses itself (the matrix's credit: the master of its owner).
type petWorld struct {
	runtime.BaseWorld
	master uint32
}

func (w *petWorld) Fact(class string, entity uint32, cfg expr.Config, inst *runtime.Instance) (expr.Value, bool) {
	switch class {
	case expr.PetOwnerClass:
		return expr.Entity{ID: w.master}, true
	case expr.PawnClass:
		return expr.Entity{ID: entity}, true
	}
	return w.BaseWorld.Fact(class, entity, cfg, inst)
}

// graphComponent is a statescript component on an entity running a graph from its Init entries.
func graphComponent(t *testing.T, entity uint32, index int) (*runtime.Component, *runtime.Instance) {
	t.Helper()
	store := scripttest.Graphs(t)
	g := store.Graph(index)
	if g == nil {
		t.Fatalf("no graph %04X", index)
	}
	comp := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: entity, World: &runtime.BaseWorld{},
		Registry: nodes.New(), Graphs: store})
	inst, err := comp.Create(g, runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	return comp, inst
}

// A heal through Baptiste's Amplification Matrix tells him what the matrix added: the matrix (0x1909) holds n9, a healing dealt
// modifier adding 1 that credits him (m_instigatorEntity: the master of the matrix), and Window of Opportunity (0x1902) takes
// guidname.MessageHealingAmplified at n70 (0x74F the amount into #20345, 0x5C the one healed into #20377), sums it with the
// damage the matrix added (n71 -> n62, #8980) and asks for criterion 4ECD at 2500 (n63). Catches: a healing dealt modifier's
// credit not collected (only damage dealt ones were) or 0xD9B told to nobody (the heal half of the sum stays 0).
func TestAHealThroughTheMatrixTellsBaptisteWhatItAdded(t *testing.T) {
	t.Parallel()
	const baptiste, ally, matrix = 0x201, 0x202, 0x300
	store := scripttest.Graphs(t)
	mg := store.Graph(0x1909)
	if mg == nil || mg.Node(9) == nil {
		t.Fatal("no graph 1909 n9")
	}
	mcomp := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: matrix, World: &petWorld{master: baptiste},
		Registry: nodes.New(), Graphs: store})
	mcomp.Launch(runtime.Launch{Graph: mg, Sender: baptiste, Instigator: baptiste})
	mcomp.StartLaunched()
	mcomp.RunFrame(1, nil)

	bcomp, inst := graphComponent(t, baptiste, 0x1902)
	bscript := &driver.BodyScript{Comp: bcomp, World: driver.NewBodyWorld(0, 0, baptiste, nil)}
	healer := newTold(0, baptiste)
	healer.script = bscript
	friend := newTold(1, ally)
	friend.script.World = driver.NewBodyWorld(1, 0, ally, nil)
	target := Target{Entity: ally, Player: friend}
	v := NewVitals(ally, 200, 0, 0)
	v.Now[0] = 100
	c := &Combat{cfg: Config{Names: scripttest.Names(), Arena: creditArena{through: map[uint32]*runtime.Component{matrix: mcomp},
		credited: madeScript{baptiste, bscript}}}, vitals: map[uint32]*Vitals{ally: v}}
	c.healThrough(healer, target, 30, nil, 0, []uint32{matrix}, nil) // 30 doubled by the matrix: 60 given, 30 of them its
	bcomp.RunFrame(1, nil)
	if v.Now[0] != 160 {
		t.Fatalf("the ally has %v after a 30 heal through the matrix from 100, want 160", v.Now[0])
	}
	got := func(id int) expr.Value {
		if va := inst.FindVar(expr.InstanceScope, id, false); va != nil {
			return va.Value()
		}
		return nil
	}
	if amount := expr.Float(got(20345)); amount != 30 {
		t.Errorf("1902 #20345 (0x74F) = %v, want the 30 the matrix added", amount)
	}
	if healed := expr.ToEntity(got(20377)); healed != ally {
		t.Errorf("1902 #20377 (0x5C) = %#x, want the ally %#x", healed, ally)
	}
}
