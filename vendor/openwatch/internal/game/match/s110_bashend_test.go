// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
)

// TestShieldBashEndsOnItsHitFrame: Brigitte's Shield Bash (0x0EE3) hangs MovementMod n20 (speed index 0 +5, ground and air
// acceleration x10, ground deceleration x0.4, character collision 0) inside Wait n21 (0.15 s); a hit sets #375 (n16 -> n140)
// or #468 (n133 -> n141), #488, and transition n143 ends n20. The client then runs the next tick on the body's own values: the
// ground friction (|v| - base speed) * per speed * run + base * run, with nothing pinning the bash speed. Playtest 6 (frames
// 17601..17605, desync csv dll-game1-20261108-092600) had the stock client predict exactly that (32.66 -> 26.70 m/s, the
// "0.82x") while the server kept n20's mods five frames longer (32.66 -> 32.60). This pins the client's rule: the tick after
// the training bot is pushed, the velocity is the friction of the un-bashed values applied to the hit frame's velocity.
func TestShieldBashEndsOnItsHitFrame(t *testing.T) {
	t.Parallel()
	a, p, b, frame := knockBotScene(t, "Brigitte", 5, nil)
	from := b.Position
	steps := []knockStep{{btnSecondary, 20}, {btnSecondary | btnPrimary, 2}, {btnSecondary, 30}}
	var vs [][3]float64
	hit := -1
	for _, s := range steps {
		for i := 0; i < s.ticks; i++ {
			frame++
			p.TakeCommands([]commands.Command{{Frame: frame, Buttons: s.buttons, Subframe: commands.NoSubframe}})
			a.run(0.016)
			vs = append(vs, p.mover.Velocity)
			if hit < 0 && math.Abs(b.Position[2]-from[2]) > 1e-3 {
				hit = len(vs) - 1
			}
			if hit >= 0 && len(vs) == hit+2 {
				goto done
			}
		}
	}
done:
	if hit < 0 || len(vs) < hit+2 {
		t.Fatalf("the bash never pushed the bot (%d ticks)", len(vs))
	}
	at, next := vs[hit], vs[hit+1]
	speed := math.Hypot(at[0], at[2])
	if speed < 25 {
		t.Fatalf("hit frame speed %.3f: not a bash", speed)
	}
	d, base := p.mover.Values(), p.mover.Data()
	rate := math.Max(0, speed-d.DecelGroundBaseSpeed)*d.DecelGroundPerSpeed*base.RunForward + d.DecelGroundBase*d.RunForward
	want := speed - 0.016*rate
	got := math.Hypot(next[0], next[2])
	t.Logf("hit tick %d: %.3f m/s, next %.3f (client friction %.3f, rate %.1f)", hit, speed, got, want, rate)
	if d.RunForward > base.RunForward {
		t.Fatalf("the tick after the hit still runs the bash's speed (run %.2f over the body's %.2f)", d.RunForward, base.RunForward)
	}
	if math.Abs(got-want) > 0.01 {
		t.Fatalf("the tick after the hit: %.3f m/s, the client's friction gives %.3f", got, want)
	}
}
