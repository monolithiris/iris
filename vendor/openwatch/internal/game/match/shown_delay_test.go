// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"strconv"
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
)

// A walker whose commands come two in one tick and none in the next, as datagrams that wait for the match's thread or a frame that
// comes just before or after its tick do, is shown to the others one step a tick under the default delay of 2 frames; with no
// delay its records move two steps, then none. Catches: "u can see players lag/jitter in movement" (user, 2026-12-07).
func TestABodyWhoseCommandsComeUnevenlyIsShownOneStepATick(t *testing.T) {
	for _, c := range []struct {
		delay  string
		smooth bool
	}{{"", true}, {"0", false}} {
		game := practice([2]int{1, 1})
		a := newBenchWith(t, game, func(d *Deps) {
			d.Collision = stageLibrary(t, game)
			d.Bots = &bots.Table{}
			d.Settings.Body = bodyscript.NewSettings(func(name string) string {
				if name == bodyscript.EnvShownDelay {
					return c.delay
				}
				return ""
			})
		})
		p, other := a.join(1, "Walker", 0), a.join(2, "Viewer", 1)
		a.spawn(p)
		a.spawn(other)
		a.pick(p, guidname.HeroSoldier76)
		a.pick(other, guidname.HeroSoldier76)
		a.run(1)
		here := p.mover.Position
		other.mover.Relocate([3]float64{here[0] + 4, here[1], here[2]})
		a.m.RemoteMovements(other) // the other client has the body from the frame after its create
		walk := func(frame int) commands.Command {
			return commands.Command{Frame: uint32(frame), Forward: 127, Yaw: p.mover.Yaw, Subframe: commands.NoSubframe}
		}
		var steps []float64
		var last [3]float64
		for i := range 70 {
			if next := a.tick + 1; next%2 == 0 {
				p.TakeCommands([]commands.Command{walk(next), walk(next + 1)})
			}
			a.step()
			for _, u := range a.m.RemoteMovements(other) {
				if u.Entity == p.body && u.Movement != nil {
					at := u.Movement.Position
					if i > 0 {
						steps = append(steps, math.Hypot(at[0]-last[0], at[2]-last[2]))
					}
					last = at
				}
			}
		}
		if len(steps) < 60 {
			t.Fatalf("delay %q: %d records of the walker, want 69", c.delay, len(steps))
		}
		low, high := math.Inf(1), 0.0
		for _, s := range steps[40:] { // walking at speed
			low, high = min(low, s), max(high, s)
		}
		t.Logf("delay %q: steps a tick %.4f to %.4f m", c.delay, low, high)
		if smooth := high-low < 0.2*high; smooth != c.smooth {
			t.Errorf("delay %q: the shown steps run %.4f to %.4f m a tick, want smooth %v", c.delay, low, high, c.smooth)
		}
	}
	if bodyscript.ShownDelayFrames("", 0) != 2 || bodyscript.ShownDelayFrames("0", 0) != 0 || bodyscript.ShownDelayFrames("7", 0) != 2 ||
		bodyscript.ShownDelayFrames(strconv.Itoa(3), 1) != 3 || bodyscript.ShownDelayFrames("", 1) != 1 || bodyscript.ShownDelayFrames("", 3) != 0 {
		t.Error("the switch reads a whole number 0 to 6, else 2")
	}
}
