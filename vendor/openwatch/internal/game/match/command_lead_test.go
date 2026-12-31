// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/world"
)

// Catches: the clock steered by the newest command that ran while a newer one waits for its tick at the link (issue #682): a client
// that leads by the frame it should was told to run Faster for ever. With OW174_COMMAND_LEAD 1 a command a frame ahead needs no
// steering, one at the packet frame Faster and one two ahead Slower.
func TestAWaitingCommandSteersTheClientsClock(t *testing.T) {
	game := practice([2]int{1, 1})
	a := newBenchWith(t, game, func(d *Deps) {
		d.Collision = stageLibrary(t, game)
		d.Bots = &bots.Table{}
		d.Settings.Body = bodyscript.NewSettings(func(name string) string {
			if name == bodyscript.EnvCommandLead {
				return "1"
			}
			return ""
		})
	})
	p := a.join(1, "Walker", 0)
	a.spawn(p)
	a.run(0.5)
	p.TakeCommands([]commands.Command{{Frame: uint32(a.tick), Subframe: commands.NoSubframe}})
	for _, c := range []struct {
		waits uint32 // the frame that waits, past the tick; 0: none
		want  world.Dilation
	}{{0, dilation(-1)}, {1, 0}, {2, dilation(1)}} {
		frame := uint32(0)
		if c.waits > 0 {
			frame = uint32(a.tick) + c.waits
		}
		a.m.CommandsWait(p, frame)
		if got := a.m.TimeDilation(p, a.tick); got != c.want {
			t.Errorf("a command %d frames past the tick waits: dilation %v, want %v", c.waits, got, c.want)
		}
	}
	if dilation(-1) == 0 || dilation(1) == 0 {
		t.Error("a clock a frame off is not steered")
	}
}
