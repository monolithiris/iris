// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
)

// copyWalk is what another client is shown of a body walked 70 ticks by commands that come two in one tick and none in the next.
type copyWalk struct {
	low, high float64 // the steps between its records at speed, m a tick
	lag       int     // the shown lag its hit test takes
	phase     float32 // the stride phase of its last record's biped block
	category  uint16
	volumes   []combat.Volume
}

func walkCopy(t *testing.T, hero string, copy bool) copyWalk {
	t.Helper()
	me := hero
	if copy {
		me = "Echo"
	}
	x := dkNew(t, me, hero)
	if copy {
		if _, err := x.a.m.FillUltimate(x.me, 1); err != nil {
			t.Fatal(err)
		}
		x.idle(0.2)
		yaw, pitch := x.aim(x.foe)
		x.play(0.05, input{buttons: btnUltimate, yaw: yaw, pitch: pitch})
		x.play(1.6, input{yaw: yaw, pitch: pitch})
		if x.me.driven() == nil {
			t.Fatalf("Echo drives no copy of %s", hero)
		}
	}
	x.idle(1.5)
	x.scene.frames[x.me] = uint32(x.a.tick)
	x.play(0.2, input{})
	id := x.me.steeredBody()
	mv, _ := x.me.steered()
	w := copyWalk{low: math.Inf(1)}
	var last [3]float64
	records := 0
	for i := range 70 {
		if next := x.a.tick + 1; next%2 == 0 {
			var pair []commands.Command
			for _, frame := range []int{next, next + 1} {
				pair = append(pair, commands.Command{Frame: uint32(frame), Forward: 127, Yaw: mv.Yaw, Subframe: commands.NoSubframe})
			}
			x.me.TakeCommands(pair)
		}
		x.a.step()
		for _, u := range x.a.m.RemoteMovements(x.foe) {
			if u.Entity != id || u.Movement == nil {
				continue
			}
			records++
			at := u.Movement.Position
			if i > 40 {
				step := math.Hypot(at[0]-last[0], at[2]-last[2])
				w.low, w.high = min(w.low, step), max(w.high, step)
			}
			last, w.phase, w.category = at, u.Movement.Biped.Phase, u.Movement.Biped.Category
		}
	}
	if records < 60 {
		t.Fatalf("copy %v: %d records of the walker, want about 69", copy, records)
	}
	w.lag = x.a.m.shownLag(x.foe, id)
	w.volumes = arena{x.a.m}.BodyVolumes(id, x.me.bodyGUID())
	return w
}

// Catches: Echo's copy shown to the others stopping and jumping, with a standing body's hit volumes while it runs (user, 2026-12-21:
// "the animation is wonky"): the kept records, the stride and the pose were of a player's own body alone, so a copy's records moved
// two steps, then none, and carried no stride. The copy of a hero is shown and hit as the hero itself under the same commands.
func TestEchosCopyIsShownWalkingAsTheHeroIs(t *testing.T) {
	t.Parallel()
	own, copied := walkCopy(t, "Soldier: 76", false), walkCopy(t, "Soldier: 76", true)
	for _, c := range []struct {
		name string
		w    copyWalk
	}{{"the hero", own}, {"the copy", copied}} {
		t.Logf("%s: steps %.4f to %.4f m, lag %d, phase %.3f, category %#x", c.name, c.w.low, c.w.high, c.w.lag, c.w.phase, c.w.category)
		if c.w.high < 0.05 || c.w.high-c.w.low > 0.2*c.w.high {
			t.Errorf("%s is shown %.4f to %.4f m a tick, want one step a tick", c.name, c.w.low, c.w.high)
		}
	}
	if copied.lag != own.lag {
		t.Errorf("the copy's shown lag is %d, the hero's %d", copied.lag, own.lag)
	}
	if copied.category != own.category || copied.phase == 0 {
		t.Errorf("the walking copy's record has category %#x and stride phase %.3f, the hero's %#x and %.3f", copied.category, copied.phase, own.category, own.phase)
	}
	if len(copied.volumes) != len(own.volumes) || len(own.volumes) == 0 {
		t.Fatalf("the copy has %d hit volumes, the hero %d", len(copied.volumes), len(own.volumes))
	}
	if copied.phase == own.phase {
		for i := range own.volumes {
			for k := range 3 {
				if d := math.Abs(copied.volumes[i].A[k] - own.volumes[i].A[k]); d > 0.001 {
					t.Errorf("hit volume %d of the walking copy is %.3f m off the hero's", i, d)
				}
			}
		}
	}
}
