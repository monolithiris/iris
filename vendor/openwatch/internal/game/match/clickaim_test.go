// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/commands"
)

// Catches (#769): a match that lets a click's aim through where the crosshair never was, that does not count it for the player's
// statistics, or that moves it with the check off.
func TestAShotGoesNoFurtherThanTheCrosshairWent(t *testing.T) {
	for value, want := range map[string]int{"": 1000, "off": 20000} {
		s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) {
			d.Settings.Body = switchLookup(map[string]string{bodyscript.EnvClickCheck: value})
		}, sceneHero{"Shooter", strikeHero, 0})
		p := s.order[0]
		send := func(click int, on bool) {
			p.TakeCommands([]commands.Command{{Frame: uint32(s.a.tick + 1), Yaw: 1000, Subframe: 128, HasClick: on, ClickYaw: click}})
			s.a.step()
		}
		send(0, false)
		send(1000, true)
		if got := p.lastCommand.ClickYaw; got != 1000 {
			t.Errorf("%s=%q: a shot at the crosshair, yaw 1000, went to %d", bodyscript.EnvClickCheck, value, got)
		}
		send(20000, true)
		if got := p.lastCommand.ClickYaw; got != want {
			t.Errorf("%s=%q: a shot sent to yaw 20000 with the crosshair at 1000 went to %d, want %d", bodyscript.EnvClickCheck, value, got, want)
		}
		all := s.a.m.combat.AimSummaries()
		if len(all) != 1 {
			t.Fatalf("%d players have aim statistics, want 1", len(all))
		}
		if counted := all[0].OffWay == 1 && all[0].Clicks == 2; counted != (value == "") {
			t.Errorf("%s=%q: %d of %d clicks count as off the crosshair", bodyscript.EnvClickCheck, value, all[0].OffWay, all[0].Clicks)
		}
	}
}
