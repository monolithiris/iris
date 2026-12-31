// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// regrownShotLate is regrownShot with Doomfist's commands arriving late ticks after the tick of their frame (a client whose
// commands travel that long; the transport holds them, as OW174_LATENCY_MS does).
func regrownShotLate(t *testing.T, late int) (ammo, previous expr.Value) {
	s := newSceneTuned(t, [2]int{1, 2}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 2})) },
		sceneHero{"Doomfist", heroNamed(t, "Doomfist"), 0}, sceneHero{"A", tankHero, 1})
	df, a := s.order[0], s.order[1]
	s.placeFrom(df, df, [3]float64{0, 0, 30})
	s.placeFrom(a, df, [3]float64{0, 0, 8})
	s.a.ackDelay(df, 2*late, nil)
	idle := func(p *Player) actor { return actor{p, steady(input{held: true})} }
	var cannon *runtime.Instance
	value := func(id int) expr.Value {
		if v := cannon.FindVar(expr.InstanceScope, id, false); v != nil {
			return v.Value()
		}
		return nil
	}
	frame := uint32(s.a.tick)
	if df.lastCommand != nil {
		frame = df.lastCommand.Frame
	}
	var queued []commands.Command
	shots, lastStart := 0, -1
	for i := 0; i < 190+late; i++ {
		var buttons int
		if i >= 40 {
			buttons = btnPrimary
		}
		frame++
		queued = append(queued, commands.Command{Frame: frame, Buttons: buttons, Subframe: commands.NoSubframe})
		if len(queued) > late {
			df.TakeCommands(queued[:1])
			queued = queued[1:]
		}
		s.drive(0.016, idle(a))
		for _, inst := range df.bodyScript.Comp.Instances() {
			if inst.Graph != nil && inst.Graph.Index == 0xD0A {
				cannon = inst
			}
		}
		if cannon == nil {
			continue
		}
		volley := cannon.MadeState(2) // n5
		if volley == nil || volley.Start == lastStart || volley.Start == 0 {
			continue
		}
		lastStart, shots = volley.Start, shots+1
		if shots == 5 {
			return value(53), value(7457)
		}
	}
	t.Fatalf("%d shots, no shot of a regrown shell", shots)
	return nil, nil
}

// Guard (p110_pingrb5, the lead of p110_pingrb4 refuted on the bench): a regrown shell's shot with Doomfist's commands 9 ticks
// late and his acknowledgements 18 ticks away (about 300 ms) keeps the 0 ms order of 0xD0A: n35 writes #53 + 1.0, n62's change
// drains before n4 begins the volley, and the shot's write posts again, so #7457 is the
// list of the regrown float, as on the client (run 20261103-184135 frames 2866/3259: client [1.0]). The live server's [1]
// there is not the latency path the bench has (late arrival, acknowledgement delay, a clock jump at any tick around the
// regrowth all leave [1.0]).
func TestARegrownShellsShotKeepsTheWatchOrderWithLateCommands(t *testing.T) {
	t.Parallel()
	ammo, prev := regrownShotLate(t, 9)
	if !isIntBelow4(ammo) {
		t.Fatalf("#53 after the regrown shell's shot is %#v, want the volley's integer", ammo)
	}
	if list, ok := prev.(expr.Array); !ok || len(list) != 1 || !expr.Same(list[0], 1.0) {
		t.Fatalf("#7457 (n62's Previous) after the regrown shell's shot with late commands is %#v, want [1.0]", prev)
	}
}
