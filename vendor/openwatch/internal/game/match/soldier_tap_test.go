// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/expr"
)

// Catches: a tap inside Soldier's cooldown between shots (0x254 #173, 0.16 s) dropped by the server while the client fires it
// as the cooldown ends. The fire button's begin takes the press as an early one (m_earlyPressDuration, 0.15 s) and posts its release
// 1 ms on; posted at now it let the button go in the frame it went down, before
// the Volley fired. Taps 7 ticks apart: shots at 0, 11 and 21, not at 0, 14 and 28.
func TestATapInsideSoldiersCooldownFiresAsItEnds(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), func(*Deps) {})
	p := a.join(1, "blue", 0)
	a.spawn(p)
	hero, ok := a.m.spawnable().Find("Soldier: 76")
	if !ok {
		t.Fatal("no Soldier: 76")
	}
	a.pick(p, hero.GUID)
	for i := 0; i < 30*62 && !p.hasBody; i++ {
		a.step()
	}
	a.run(5)
	inst := p.bodyScript.Comp.Running(0x254)
	if inst == nil {
		t.Fatal("no graph 0x254")
	}
	ammo := inst.FindVar(0, 53, false)
	if ammo == nil {
		t.Fatal("no ammunition variable")
	}
	var shots []int
	last := expr.Int(ammo.Value())
	frame := uint32(500000)
	for tick := 0; tick < 30; tick++ {
		buttons := 0
		if tick%7 == 0 {
			buttons = btnPrimary
		}
		frame++
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: buttons, Subframe: commands.NoSubframe}})
		a.run(0.016)
		if now := expr.Int(ammo.Value()); now != last {
			shots = append(shots, tick)
			last = now
		}
	}
	want := []int{0, 11, 21}
	if len(shots) != len(want) {
		t.Fatalf("shots at ticks %v, want %v", shots, want)
	}
	for i := range want {
		if shots[i] != want[i] {
			t.Fatalf("shots at ticks %v, want %v", shots, want)
		}
	}
}
