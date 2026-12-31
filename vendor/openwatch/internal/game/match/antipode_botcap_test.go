// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"errors"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Antipode (Moira, 0x1007 n60) wants seven bodies other than hers in Coalescence's beam at once, enemies (#1184) and allies
// (#1871) together, and a deployable fills no place in it: one tester needs seven admin bots in one match. The cap
// (gamehost.MaxBots) takes them, and the bot past the cap is still refused.
// Catches: a cap below seven, which left Antipode untestable on bots.
func TestSevenAdminBotsFitInOneMatchForAntipode(t *testing.T) {
	a := newBenchWith(t, practice([2]int{1, 0}), serverOnly(nil))
	a.m.bots = nil
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroMoira)
	for i := 0; i < 30*62 && !p.hasBody; i++ {
		a.step()
	}
	if err := a.m.Teleport(p, [3]float64{52, 1, 25}); err != nil { // the open floor out of the spawn room (botPressBench)
		t.Fatal(err)
	}
	a.play(p, 0, 1)
	if gamehost.MaxBots < 7 {
		t.Errorf("MaxBots %d: Antipode needs seven bodies", gamehost.MaxBots)
	}
	for i := range gamehost.MaxBots {
		team := gamehost.BotEnemy
		if i%2 == 1 {
			team = gamehost.BotSelf
		}
		at := [3]float64{48 + float64(i), 1, 20}
		if _, err := a.m.SpawnBot(p, guidname.HeroReinhardt, gamehost.BotOptions{Team: team, Passive: true, Place: &gamehost.BotPlace{At: &at}}); err != nil {
			t.Fatalf("bot %d of %d: %v", i+1, gamehost.MaxBots, err)
		}
	}
	at := [3]float64{48, 1, 18}
	if _, err := a.m.SpawnBot(p, guidname.HeroReinhardt, gamehost.BotOptions{Passive: true, Place: &gamehost.BotPlace{At: &at}}); !errors.Is(err, gamehost.ErrTooManyBots) {
		t.Errorf("the bot past the cap: %v, want ErrTooManyBots", err)
	}
}
