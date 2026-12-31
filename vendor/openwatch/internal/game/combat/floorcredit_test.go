// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// A hit that Immortality Field's floor takes down to a tenth of the ally's health tells Baptiste what the floor kept off: 0x1763
// n1 is the StateUnkillable the field puts on an ally (m_optLowestRecoverableHealthPercentage 0.1, m_source the master of the
// field), and Stand By Me (0x1761 n40) takes guidname.MessageDamageAmplified with a negative amount (0x74D into #20345, n42 < 0),
// the ally (0x5C into #20377) and the attacker (0x0A into #41, an enemy at n48), summing the amounts per ally towards the
// ally's #19452 (n39, n38) and asking for criterion 4ECE at the fourth ally saved (n31). Catches: a floor that tells nobody
// (only damage dealt modifiers told their credit; the field's save was never counted).
func TestAFloorThatKeepsAHitOffTellsTheFieldsMaster(t *testing.T) {
	t.Parallel()
	const baptiste, ally, foe, field = 0x201, 0x202, 0x203, 0x400
	store := scripttest.Graphs(t)
	fg := store.Graph(0x1763)
	if fg == nil || fg.Node(1) == nil {
		t.Fatal("no graph 1763 n1")
	}
	acomp := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: ally, World: &petWorld{master: baptiste},
		Registry: nodes.New(), Graphs: store})
	finst := acomp.Launch(runtime.Launch{Graph: fg, Sender: field, Instigator: field})
	acomp.StartLaunched()
	acomp.RunFrame(1, nil)
	var floor *runtime.State
	for _, s := range finst.States() {
		if s.Node.Pos == 1 && s.Active {
			floor = s
		}
	}
	if floor == nil {
		t.Fatal("1763 n1 is not on")
	}

	bcomp, inst := graphComponent(t, baptiste, 0x1761)
	bscript := &driver.BodyScript{Comp: bcomp, World: driver.NewBodyWorld(0, 0, baptiste, nil)}
	friend := newTold(1, ally)
	friend.script = &driver.BodyScript{Comp: acomp, World: driver.NewBodyWorld(1, 0, ally, nil)}
	shooter := newTold(2, foe)
	shooter.script.World = driver.NewBodyWorld(2, 0, foe, nil)
	v := NewVitals(ally, 200, 0, 0)
	v.Now[0] = 25
	c := &Combat{cfg: Config{Names: scripttest.Names(), NoMods: true, Arena: creditArena{credited: madeScript{baptiste, bscript}}},
		vitals: map[uint32]*Vitals{ally: v}}
	c.SetUnkillable(ally, floor, true)
	c.damage(standing{shooter}, Target{Entity: ally, Player: friend}, 30, false, Package{}, 0, false) // 25 down to the floor 20: 25 of 30 kept off
	bcomp.RunFrame(1, nil)
	if v.Now[0] != 20 {
		t.Fatalf("the ally has %v after 30 from 25 under a 20 floor, want 20", v.Now[0])
	}
	got := func(id int) expr.Value {
		if va := inst.FindVar(expr.InstanceScope, id, false); va != nil {
			return va.Value()
		}
		return nil
	}
	if amount := expr.Float(got(20345)); amount != -25 {
		t.Errorf("1761 #20345 (0x74D) = %v, want -25, what the floor kept off", amount)
	}
	if victim := expr.ToEntity(got(20377)); victim != ally {
		t.Errorf("1761 #20377 (0x5C) = %#x, want the ally %#x", victim, ally)
	}
	if attacker := expr.ToEntity(got(41)); attacker != foe {
		t.Errorf("1761 #41 (0x0A) = %#x, want the attacker %#x", attacker, foe)
	}
}

// standing is a told combatant that stands at the origin.
type standing struct{ *told }

func (standing) Feet() Vec        { return Vec{} }
func (standing) BodyGUID() uint64 { return 0 }
func (standing) Crouched() bool   { return false }
func (standing) Team() int        { return 1 }
func (standing) BodyMover() *mover.Mover {
	return &mover.Mover{}
}
