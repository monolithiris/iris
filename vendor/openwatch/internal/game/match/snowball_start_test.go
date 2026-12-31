// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

func TestSnowballDeathmatchStartsWithTwoPlayersAsMei(t *testing.T) {
	t.Parallel()
	const ecopointWinter = 0x080000000000070D
	game, ok := testDeps(t).Maps.Find(ecopointWinter, snowballDeathmatchMode, "Snowball Deathmatch", true, []int{8})
	if !ok {
		t.Fatal("no Snowball Deathmatch on Ecopoint")
	}
	for _, tc := range []struct {
		name   string
		room   bool
		manual bool
	}{
		{name: "Arcade"},
		{name: "Room", room: true},
		{name: "Manual room", room: true, manual: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var a *bench
			if tc.room {
				c := Custom{On: true, Owner: 1}
				if tc.manual {
					c.ModeRules = []gamehost.HeroSetting{{ID: 0x25C8, Kind: gamehost.SettingEnum, Bits: startManual}}
				}
				a = newCustomBench(t, game, c)
			} else {
				a = newBenchCard(t, game, 0x0630000000000107, nil)
			}
			ps := []*Player{a.join(1, "Alpha", 0), a.join(2, "Bravo", 0)}
			for _, p := range ps {
				a.ackDelay(p, 2, nil)
				a.spawn(p)
			}
			if tc.manual {
				a.run(2)
				if stage := modeStage(a); stage != 0 {
					t.Fatalf("manual room started by itself at stage %d", stage)
				}
				a.m.StartGameMode()
			}
			for sec := 0; sec < 55 && !a.m.controlReleased(); sec++ {
				a.run(1)
			}
			if !a.m.controlReleased() {
				t.Fatalf("two players are still waiting at stage %d", modeStage(a))
			}
			a.run(1)
			for _, p := range ps {
				if !p.hasBody || p.hero.GUID != guidname.HeroMei || instanceOf(p, 0xCD4) == nil {
					t.Errorf("%s did not spawn as Mei with a snowball blaster", p.name)
				}
			}
		})
	}
}
