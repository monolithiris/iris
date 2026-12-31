// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
)

// haltOrb is the Halt! orb's entity definition (0x0CCB n8's m_projectileEntity, graph 0x0CCC).
const haltOrb = guidname.EntityHaltOrb

// Orisa's Halt! starts its cooldown when the orb is gone, not when it is fired: the hero graph 0x0CCB's entry n42 begins
// BooleanSwitch n40 (does #5875, the orb volley n8 wrote, exist?); true begins BooleanSwitch n43 on the same test, whose false
// (the orb no longer exists) runs SetVar n41, #61 := #472, and #61 is the Ability n4's out_CooldownVar. #472 is n44's value:
// STUConfigVarAbilityCooldownDuration of 6 (m_baseDuration) with a 1 when the lookup m_scalar has nothing (the default). So the cooldown is the 6 s
// after the orb went, whether it was re-pressed (0x3F) or flew to its end (range 100 m, detonated), and a press before
// it is over fires no orb. Both ways the orb pulls (0x0CCC n4), then n3 (0.5 s) -> n2 takes it away.
func TestTheHaltCooldownStartsWhenTheOrbIsGone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		repress int // frame of the re-press, 0 for none
	}{{"re-pressed", 21}, {"left to fly", 0}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a, p, _, frame := knockBotScene(t, "Orisa", 6, nil)
			const halt = 29 // logical button of Halt! (n4 m_startButton)
			orb, gone, started, extra := uint32(0), 0, 0, 0
			peak := 0.0
			for i := 1; i <= 900; i++ {
				var buttons int
				if i == 1 || i == c.repress || (started > 0 && i == started+30) {
					buttons = btnSecondary
				}
				frame++
				p.TakeCommands([]commands.Command{{Frame: frame, Buttons: buttons, Subframe: commands.NoSubframe}})
				a.run(0.016)
				for _, r := range a.m.combat.Rockets() {
					if r.Definition == haltOrb && r.Shot != nil && r.Shot.FinishBound {
						t.Fatalf("Halt's shot finishes its bound orb %08X at its end (Projectiles.finishBound): Sigma's rock alone gets one (review of #419)", r.Entity)
					}
					if r.Definition == haltOrb && r.Entity != 0 && r.Entity != orb {
						if orb != 0 {
							extra++
						}
						if orb == 0 {
							orb = r.Entity
						}
					}
				}
				if orb != 0 && gone == 0 && a.m.madeSet().Get(orb) == nil {
					gone = i
				}
				left, ok := abilityCooldownLeft(p, halt)
				if !ok {
					t.Fatalf("frame %d: Orisa has no running Ability on logical button %d", i, halt)
				}
				if left > 0 && started == 0 {
					started = i
				}
				peak = max(peak, left)
			}
			t.Logf("orb %d gone at frame %d, cooldown from frame %d, peak %.3f s, extra orbs %d", orb, gone, started, peak, extra)
			if orb == 0 {
				t.Fatal("Halt! fired no orb")
			}
			if gone == 0 {
				t.Fatal("the orb never went (0x0CCC n2)")
			}
			if started < gone || started > gone+2 {
				t.Fatalf("the cooldown started at frame %d, the orb went at frame %d: want it on the orb's going (0x0CCB n43 false -> n41)", started, gone)
			}
			if peak < 5.9 || peak > 6.05 {
				t.Fatalf("the cooldown peaked at %.3f s: want #472, 6 s (0x0CCB n44)", peak)
			}
			if extra != 0 {
				t.Fatalf("a press 30 frames into the cooldown fired %d more orbs: want none until it is over", extra)
			}
		})
	}
}
