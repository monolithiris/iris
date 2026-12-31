// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// Catches: a made body walked by its own drive (petDrive: no player its master, no AI move request; MoveBody hands it the
// frame and returns before its mover steps) ran at its full run whatever movement mods its graphs held, where its mover
// multiplies its run speeds by the scalar of mod index 0. A Nulltrooper's drive runs 1 s of a
// straight way at its full run with no mod, at half of it under a mod that halves its speed, and not at all under one that
// sets it to 0, keeping its way for when the hold ends.
func TestAMadeBodysOwnDriveRunsAtItsModdedSpeed(t *testing.T) {
	a, p := earlierUprisingBench(t)
	at := p.feet()
	const nulltrooper = 0x040000000000184A
	id, ok := a.m.madeSet().MakeEntity(nodes.Making{Definition: nulltrooper, Maker: GameModeEntity, HasTeam: true, Team: 1,
		Position: expr.Vec3{X: at[0] + 20, Y: at[1], Z: at[2]}})
	if !ok {
		t.Fatal("no Nulltrooper")
	}
	e := a.m.made.Get(id)
	mv := e.Mover()
	if mv == nil {
		t.Fatal("the Nulltrooper has no mover")
	}
	d := a.m.petDrive(e)
	full := d.fullRun()
	if full <= 0 {
		t.Fatalf("the Nulltrooper's full run is %v", full)
	}
	run := func(scale float64, mods map[mover.ModKey]mover.ModSpec) {
		t.Helper()
		mv.TrackMods(mods, a.m.tick-1) // they act from the tick on
		from := d.at()
		d.way, d.from = [][3]float64{{from[0] + 100, from[1], from[2]}}, from
		d.step(1)
		to := d.at()
		if got, want := math.Hypot(to[0]-from[0], to[2]-from[2]), full*scale; math.Abs(got-want) > 1e-3 {
			t.Errorf("under a speed scale of %v the drive ran %.3f m in 1 s, want %.3f", scale, got, want)
		}
		if len(d.way) == 0 {
			t.Errorf("under a speed scale of %v the drive dropped its way", scale)
		}
	}
	run(1, nil)
	run(0.5, map[mover.ModKey]mover.ModSpec{{1, 2, 3}: {Index: 0, Op: mover.OpMultiply, Value: 0.5}})
	run(0, map[mover.ModKey]mover.ModSpec{{1, 2, 3}: {Index: 0, Op: mover.OpSet, Value: 0}})
}
