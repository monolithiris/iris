// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/jamcodec"
	"openwatch/internal/testutil"
)

// Widowmaker's AimSpeed (0x1B n35) reads #7648 on the client. The last 21604 used to
// discard the first message and leave the scope at its default 30%.
func TestWidowScopedSensitivityReachesTheOwner(t *testing.T) {
	t.Parallel()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, practice([2]int{1, 0}), nil)
	p := a.join(1, "Widow", 0)
	view := viewOf(t, a, p)
	a.ackDelay(p, 1, nil)
	send := func(first, last bool, entries ...any) {
		t.Helper()
		wire, err := codec.Encode(messages.HeroOptionsID, jamcodec.Message{"+0x78": entries, "+0x90": first, "+0x91": last})
		if err != nil {
			t.Fatal(err)
		}
		_, value, err := codec.ReadMessage(wire)
		if err != nil {
			t.Fatal(err)
		}
		a.m.HeroOptions(p, value)
	}
	send(true, false,
		heroOptionEntry(0, 0x0D80000000002090, 0x0D80000000002092),
		heroOptionEntry(guidname.HeroWidowmaker, 0x0D80000000001DE0, 0x3FD83FE5C0000000),
		heroOptionEntry(guidname.HeroLucio, guidname.IdentifierLucioHoldForCrossfade, 1),
		heroOptionEntry(guidname.HeroLucio, guidname.IdentifierLucioBackwardsWallRide, 1))
	send(false, true, heroOptionEntry(guidname.HeroLucio, guidname.IdentifierLucioWallJumpOnRelease, 0))
	a.spawn(p)
	a.pick(p, guidname.HeroWidowmaker)
	a.run(1)
	s := &scene{t: t, a: a, frames: map[*Player]uint32{}}
	s.drive(0.6, actor{p, steady(input{buttons: btnSecondary, held: true})})
	if !view.State(p.body, 0x1B, a.m.deps.Graphs.Graph(0x1B).Node(35).State) {
		t.Fatal("the owner has no active AimSpeed while scoped")
	}
	check := func(want float64) {
		t.Helper()
		if got := view.EvalNode(p.body, 0x1B, 35, "m_scalar", nil); got != expr.F32(want) {
			t.Errorf("scope scalar = %v, want %v", got, want)
		}
	}
	check(0.3789)
	send(true, true)
	s.drive(0.2, actor{p, steady(input{})})
	check(0.3)
}
