// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
)

// A picked hero's new body has as its last input frame the first frame the client predicts of it, the one after the tick the
// create's state sits at, as the client's new body stamps it (+0x24 of the owner's record), whatever the client's lead, and keeps
// it while no key moves it. Catches: the server's record saying "no input ever" for the first frames of every pick, and the
// newest queued command taken for it (a frame late at a lead of 2: LIVE 2026-11-30 pf1, client 1614, server 1615).
func TestAPickedBodysLastInputIsThePicksFrame(t *testing.T) {
	t.Parallel()
	for _, lead := range []int{1, 2, 3} {
		a := newBenchWith(t, practice([2]int{1, 0}), nil)
		p := a.join(1, "blue", 0)
		a.spawn(p)
		command := func() { // the client's frames follow the packet frames, its lead ahead (correction.go)
			p.TakeCommands([]commands.Command{{Frame: uint32(a.m.tick + lead), Subframe: commands.NoSubframe}})
			a.run(0.016)
		}
		command()
		a.pick(p, chargeHero)
		for i := 0; i < 30*62 && !(p.hasBody && p.hero.GUID == chargeHero); i++ {
			command()
		}
		if !(p.hasBody && p.hero.GUID == chargeHero) {
			t.Fatalf("lead %d: no body of the pick", lead)
		}
		want := p.bodyTick + 1
		for i := 0; i < 5; i++ {
			command()
		}
		if s := p.mover.Snapshot(0); !s.HasInput || s.InputFrame != want {
			t.Errorf("lead %d: last input frame %d (has %v), want %d, the frame after the pick's tick", lead, s.InputFrame, s.HasInput, want)
		}
	}
}
