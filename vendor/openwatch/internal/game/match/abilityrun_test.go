// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// abilityHeldOff says whether a stacked ability on the logical button cannot take its stack variable now: another active
// state holds the variable at a higher priority (Elimination's round intro: the camera director 0xD42 applies message 0x72A,
// whose entry in the respawn cycle 0xC8E (n47 -> n49) holds the ability stack variable 33 at priority 20 until the intro ends).
func abilityHeldOff(p *Player, button int) bool {
	for _, inst := range p.bodyScript.Comp.Instances() {
		for _, st := range inst.States() {
			a, ok := st.H.(*nodes.Ability)
			if !ok || !st.Active || a.StartButton() != button {
				continue
			}
			target, ok := expr.Lvalue(st.Node.Field("m_out_StackVar"))
			push := st.Node.Field(stuname.M_stackPriorityToSet)
			if !ok || push == nil {
				continue
			}
			if !runtime.WouldStackToTop(inst.FindVar(target.Scope, target.ID, true), st.StackPriority(push), st) {
				return true
			}
		}
	}
	return false
}

// abilityRunning says whether an ability started by the logical button runs (the reader of Is Using Ability).
func abilityRunning(p *Player, button int) bool {
	for _, inst := range p.bodyScript.Comp.Instances() {
		for _, st := range inst.States() {
			if a, ok := st.H.(*nodes.Ability); ok && st.Active && a.Flags&nodes.AbilityRunning != 0 && a.StartButton() == button {
				return true
			}
		}
	}
	return false
}

// Catches: an ability pushed onto its stack variable and taken off at once, so that it never runs (Is Using Ability always
// false): on the practice floor a tap of Ability 1 (command bit 0x08 -> logical button 35) runs the ability of Genji (Swift
// Strike, stacked), Tracer (Blink) and Reaper (Wraith Form) for several ticks, and Winston's Jump Pack starts its cooldown
// (its ability state starts and stops within the press's tick, the leap running on outside the Ability's running subgraph;
// whether stock Is Using Ability reads true during the leap is not verified).
func TestAbilityOneRunsAfterATapOnFourHeroes(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	for _, name := range []string{"Genji", "Tracer", "Winston", "Reaper"} {
		var guid uint64
		for _, h := range deps.Spawnable.All() {
			if h.Name == name {
				guid = h.GUID
			}
		}
		if guid == 0 {
			t.Fatalf("no hero %s", name)
		}
		s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
		p := s.a.join(1, "A", 0)
		s.order = append(s.order, p)
		s.a.spawn(p)
		s.a.pick(p, guid)
		drive := ackedDrive(s, p)
		drive(3, nil)
		running := 0
		for i := 0; i < 40; i++ {
			in := input{pitch: -4000}
			if i < 3 {
				in.buttons = 0x08
			}
			drive(0.016, &in)
			if abilityRunning(p, 35) {
				running++
			}
		}
		started := false
		for _, inst := range p.bodyScript.Comp.Instances() {
			for _, st := range inst.States() {
				if a, ok := st.H.(*nodes.Ability); ok && st.Active && a.StartButton() == 35 {
					started = started || expr.Float(a.Payload()["cur"]) > 0
				}
			}
		}
		t.Logf("%s: ability 1 ran %d of 40 ticks; cooldown started %v", name, running, started)
		if running < 2 && !started {
			t.Errorf("%s: ability 1 neither ran nor started its cooldown after a tap (ran %d ticks)", name, running)
		}
		if running < 2 && name != "Winston" {
			t.Errorf("%s: ability 1 ran %d ticks after a tap, want it to run", name, running)
		}
	}
}
