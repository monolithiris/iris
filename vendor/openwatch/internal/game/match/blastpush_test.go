// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/commands"
)

// concussiveBlastTag is the ModifyHealth tag Pharah's 0x7B tests in a kill's blow tags for Clearing the Area (n21).
const concussiveBlastTag = 0x0D80000000000657

// An explosion's knock of an enemy is the shooter's push (combat.knockAround records it as a damage package's knock is
// recorded): after Pharah's Concussive Blast and Junkrat's Concussion Mine the training bot's last push is the hero's, so a
// fall in the push window is the hero's environmental kill. Seen in game 2026-11-17: the blast put a bot over Eichenwalde's
// wall and its death was its own. Catches: the blast's knock left out of the push book (the bot's push missing), or kept
// without its tags (the fall then is no Concussive Blast kill for Clearing the Area).
func TestAnExplosionsKnockIsTheShootersPush(t *testing.T) {
	t.Parallel()
	for _, c := range knockCases {
		if c.ability != "Concussive Blast" && c.ability != "Concussion Mine" {
			continue
		}
		t.Run(c.ability, func(t *testing.T) {
			t.Parallel()
			a, p, b, frame := knockBotScene(t, c.hero, c.gap, knockTune(t, c))
			raiseHero(a, p, c)
			for _, s := range c.steps {
				for i := 0; i < s.ticks; i++ {
					frame++
					p.TakeCommands([]commands.Command{knockCommand(frame, s)})
					a.run(0.016)
				}
			}
			push, _, ok := a.m.combat.PushOf(b.Entity)
			if !ok || push.Instigator != p.body {
				t.Fatalf("%s: the bot's last push is %+v (found %v), want %s's (body %08X)", c.ability, push, ok, c.hero, p.body)
			}
			// Pharah's 0x7B awards Clearing the Area on an Eliminated whose blow tags (#7287) hold Concussive Blast's 0x657.
			if c.ability == "Concussive Blast" && !slices.Contains(push.Tags, concussiveBlastTag) {
				t.Errorf("the blast's push carries the tags %X, want Concussive Blast's %X among them", push.Tags, uint64(concussiveBlastTag))
			}
		})
	}
}
