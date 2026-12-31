// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
)

// Catches: D.Va's "hold" Boosters option doing nothing. The Boosters graph 0x47E picks its branch at n58 by the hero option
// #12259 (01C.2FE3, D.Va's own option in 054.0126, default 0): true takes n59, whose button release (onComingUpPlug) ends the
// flight; false takes n20, where a second press does. The graph runs on the mech, a body pet her controls drive, and the
// client's 21604 reached only her own (parked pilot) body, so the mech kept the default and flew on after the release. Each
// case holds Shift for 0.5 s and lets go: with the option sent (before the hero was picked, or while the mech lives) the
// flight ends within 0.3 s of the release; without it (toggle) it goes on.
func TestS121DVaHoldBoostersStopOnRelease(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	var dva uint64
	for _, h := range deps.Spawnable.All() {
		if h.Name == "D.Va" {
			dva = h.GUID
		}
	}
	const holdOption = guidname.IdentifierDVaHoldBoosters
	hold := jamcodec.Message{"+0x78": []any{
		jamcodec.Message{"+0x0": dva, "+0x8": uint64(holdOption), "+0x10": uint64(1)},
	}, "+0x90": true, "+0x91": true}
	for _, c := range []struct {
		name         string
		early, late  bool // the 21604 before the pick, or once the mech drives
		stopsRelease bool
	}{{"toggle", false, false, false}, {"hold sent before the pick", true, false, true}, {"hold sent while driving", false, true, true}} {
		s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
		p := s.a.join(1, "A", 0)
		s.order = append(s.order, p)
		if c.early {
			s.a.m.HeroOptions(p, hold)
		}
		s.a.spawn(p)
		s.a.pick(p, dva)
		drive := ackedDrive(s, p)
		drive(1, nil)
		d := p.driven()
		if d == nil || d.mover == nil {
			t.Fatalf("%s: D.Va drives no mech", c.name)
		}
		if c.late {
			s.a.m.HeroOptions(p, hold)
		}
		mv := d.mover
		flew := false
		for range 31 { // Shift held 0.5 s
			drive(0.016, &input{pitch: -2000, buttons: 0x08})
			flew = flew || mv.Flying()
		}
		if !flew {
			t.Fatalf("%s: the Boosters never flew", c.name)
		}
		for range 19 { // 0.3 s after the release
			drive(0.016, &input{pitch: -2000})
		}
		t.Logf("%s: flying 0.3 s after the release: %v", c.name, mv.Flying())
		if c.stopsRelease && mv.Flying() {
			t.Errorf("%s: the mech still flies 0.3 s after Shift was let go, want the hold option to end it", c.name)
		}
		if !c.stopsRelease && !mv.Flying() {
			t.Errorf("%s: the flight ended on the release, want toggle to fly on", c.name)
		}
	}
}
