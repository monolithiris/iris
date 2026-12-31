// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
)

// s114bashOn is whether Shield Bash's (0x0EE3) MovementMod n20 is on in the player's body script.
func s114bashOn(p *Player) bool {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index != 0x0EE3 {
			continue
		}
		for _, st := range inst.States() {
			if st.Active && st.Node.Pos == 20 {
				return true
			}
		}
	}
	return false
}

// TestS114BashOnAHeroEndsWithItsMods: playtest 6 (frames 17601..17605) had the live server keep n20's mods five frames after
// the stock client dropped them on a bash into a hero. This pins the bench half of it: Brigitte bashing a hero bot (not the
// training bot of TestShieldBashEndsOnItsHitFrame) with her client acknowledging every chunk 5 ticks late (ackDelay, so
// BodyScript.EndInFlight is live) loses the bash speed on the tick after n20 ends. Replaying play6 without its enemies
// (TestReplayInputsProbe) also ends n20 at 17600 and brakes at 17601 as the client did, so the live hold needs something the
// bench and the replay lack (s114).
func TestS114BashOnAHeroEndsWithItsMods(t *testing.T) {
	t.Parallel()
	a, p, bot, frame := heroBotKnockScene(t, knockCase{hero: "Brigitte", gap: 5})
	a.ackDelay(p, 5, nil)
	from := bot.mover.Position
	steps := []knockStep{{btnSecondary, 20}, {btnSecondary | btnPrimary, 2}, {btnSecondary, 30}}
	was, hit, ended := false, false, -1.0
	for _, s := range steps {
		for i := 0; i < s.ticks; i++ {
			frame++
			p.TakeCommands([]commands.Command{{Frame: frame, Buttons: s.buttons, Subframe: commands.NoSubframe}})
			a.run(0.016)
			v := p.mover.Velocity
			speed := math.Hypot(v[0], v[2])
			q := bot.mover.Position
			hit = hit || math.Hypot(q[0]-from[0], q[2]-from[2]) > 1e-3
			on := s114bashOn(p)
			switch {
			case ended >= 0:
				if speed > ended-3 {
					t.Fatalf("the tick after n20 ended: %.3f m/s, the bash's %.3f kept", speed, ended)
				}
				if !hit {
					t.Fatal("the bash never pushed the hero bot")
				}
				return
			case was && !on:
				ended = speed
			}
			was = was || on
		}
	}
	t.Fatal("n20 never ended")
}
