// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/bots"
)

// User playtest 2026-11-01 (live 2f8c4b7e): in "Destroy the training bots" a bot's health locked at random and the HUD said "1
// bot remaining" with every bot destroyed. The player does not wait for each bot as the step names it: all three of a round
// stand at once and he shoots them in any order. Each one must still die (its 0x0A5B: #253 <= 0 -> 0x523 to the mode, gone 2 s
// later) and the step must count six and end (ability step 4).
func TestTheTutorialsTrainingBotsDieInAnyOrderAndEndTheWeaponStep(t *testing.T) {
	t.Parallel()
	a, p := pastTheMelee(t)
	seen := map[uint32]bool{} // bodies and controllers: an id is never given twice (combat.NewBotEntity)
	for round, vars := range [][3]int{{0x1CBC, 0x1CBE, 0x1CBF}, {0x1CC2, 0x1CC4, 0x1CC5}} {
		var all [3]*bots.Bot
		a.waitFor(p, 60, fmt.Sprintf("round %d: the step's three training bots", round), func() bool {
			for i, v := range vars {
				if all[i] = a.botNamed(0x0B57, v); all[i] == nil {
					return false
				}
			}
			return true
		})
		for i, b := range all {
			for _, id := range []uint32{b.Entity, b.NoticeEntity} {
				if seen[id] {
					t.Fatalf("round %d: the bot %X has the id %08X a gone bot had (the client ignores a destroyed id for 30 s)", round, vars[i], id)
				}
				seen[id] = true
			}
		}
		for i := 2; i >= 0; i-- { // the last made first
			b := all[i]
			a.keepAt(30, fmt.Sprintf("round %d: shooting the bot %X (%08X) down (invincible %v, unkillable %v)", round, vars[i], b.Entity,
				a.m.combat.Invincible(b.Entity), a.m.combat.Unkillable(b.Entity)), func() {
				a.strike(p, b, 4, btnPrimary, 20)
				if ammo(p) == 0 {
					a.strike(p, b, 4, btnReload, 1)
					a.strike(p, b, 4, 0, 100)
				}
			}, func() bool { return !a.has(b) })
		}
	}
	a.waitFor(p, 60, "the ability step begins", func() bool { return a.phase() == 4 })
}
