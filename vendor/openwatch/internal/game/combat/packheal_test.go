// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// packTag is the tag of a health pack's heal (0x46 n0's ModifyHealth), which Survival Expert (0xBA4 n4) looks for.
const packTag = 0x0D800000000004AB

// A health pack's heal credits nobody (its instigator is no player, Modify's healFrom(nil, ...)), yet the one healed is told
// "healed" with the amount and the pack's tags: Survival Expert (0xBA4, criterion 1B8C) sums at n3 into #7051 every heal
// whose tags hold 0x4AB (n4) and asks for its criterion at 900 (n6). Catches: a heal with no healer told to nobody (#7051
// stays 0 and the achievement never comes).
func TestAHealthPacksHealReachesSurvivalExpert(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	g := store.Graph(0xBA4)
	if g == nil || g.Node(3) == nil {
		t.Fatal("no graph 0BA4 n3")
	}
	comp := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0x101, World: &runtime.BaseWorld{},
		Registry: nodes.New(), Graphs: store})
	inst, err := comp.Create(g, runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	comp.Set(7059, true) // the match plays (0xBA4 n8)
	player := newTold(0, 0x101)
	player.script = &driver.BodyScript{Comp: comp, World: driver.NewBodyWorld(0, 0, 0x101, nil)}
	v := NewVitals(0x101, 200, 0, 0)
	v.Now[0] = 50
	c := &Combat{cfg: Config{Names: scripttest.Names(), NoMods: true, Arena: noGhosts{}}, vitals: map[uint32]*Vitals{0x101: v}}
	target := Target{Entity: 0x101, Player: player}
	c.healFrom(nil, target, 75, Package{Tags: []uint64{packTag, 0x0D8000000000025A}}, 0x300) // the large pack's 75 (0x300: the pack)
	c.healFrom(nil, target, 50, Package{Tags: []uint64{0x0D8000000000025A}}, 0x300)          // a heal without the pack's tag counts nothing
	comp.RunFrame(1, nil)
	var sum float64
	if va := inst.FindVar(expr.InstanceScope, 7051, false); va != nil {
		sum = expr.Float(va.Value())
	}
	if sum != 75 {
		t.Errorf("0BA4 #7051 after a pack's 75 and another 50 = %v, want 75", sum)
	}
}

// noGhosts is an arena with no made entities.
type noGhosts struct{ Arena }

func (noGhosts) Ghosts() []observers.Body { return nil }

// drivingPackPlayer is a combatant whose controls drive a body pet (D.Va's mech): the first target is that pet.
type drivingPackPlayer struct {
	phasePackagePlayer
	drive Drive
}

func (p drivingPackPlayer) Driving() (Drive, bool) { return p.drive, true }

// A health pack's ModifyHealth has no player behind it. Modify still heals a body, but used to skip a Pet target, so a
// hurt mech that took the pack gained 0 (#242). Catches: pack heal leaves a driven pet at the same total.
func TestAPackHealReachesADrivenPet(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	const pilotID, mechID, padID = uint32(0x101), uint32(0xA0040004), uint32(0x800000B9)
	const bodyGUID = uint64(0x0400000000000022)
	pilot := drivingPackPlayer{
		phasePackagePlayer: phasePackagePlayer{newTold(0, pilotID), 0},
		drive:              Drive{Entity: mechID, Body: bodyGUID},
	}
	v := NewVitals(mechID, 600, 0, 0)
	v.Damage(100)
	before := v.Total()
	pad := runtime.NewComponent(runtime.Config{Entity: padID, Registry: nodes.New(), Names: scripttest.Names(), Graphs: store})
	inst, err := pad.Create(store.Graph(0x46), runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	var heal *runtime.State
	for _, n := range store.Graph(0x46).Nodes {
		if n.Class == "STUStatescriptStateModifyHealth" {
			heal = inst.State(n.State)
			break
		}
	}
	if heal == nil {
		t.Fatal("graph 0x46 has no ModifyHealth state")
	}
	c := &Combat{cfg: Config{
		Arena:  phasePackageArena{players: []Combatant{pilot}},
		Movers: mover.NewMovers(store, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()}),
		NoMods: true,
	}, vitals: map[uint32]*Vitals{mechID: v}}
	targets := c.targets()
	if len(targets) == 0 || targets[0].Entity != mechID || !targets[0].Pet {
		t.Fatalf("driven pet is not the first target: %+v", targets)
	}
	c.Modify(heal, data.Object{"m_behavior": 0, "m_amount": 75.0}, mechID, 1)
	if got := v.Total() - before; got != 75 {
		t.Fatalf("pack heal on the driven pet gave %v, want 75 (total %v from %v)", got, v.Total(), before)
	}
}
