// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/correction"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/world"
)

// Catches mv2 (ex7): an admin teleport (Match.Teleport, the autotest `teleport X,Y,Z`) moved only the server's mover; the owner's
// client predicts its own body and was corrected only while a server-only movement moved it (correctionPlayer.ServerMoves), so it
// never got a record and its body stayed where it was. Now the owner gets a record of its body at the new place with a raised
// break counter.
func TestAnAdminTeleportReachesTheOwnersClient(t *testing.T) {
	t.Parallel()
	s := &scene{t: t, a: newBenchWith(t, practice([2]int{1, 0}), func(d *Deps) {
		d.Settings.Corrector = correction.New(bodyscript.NewSettings(func(string) string { return "" }))
	}), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, guidname.HeroTracer)
	drive := ackedDrive(s, p)
	drive(1, nil)
	if !p.hasBody {
		t.Fatal("no body")
	}
	s.a.m.RemoteMovements(p)
	breakBefore := p.mover.Break()
	to := [3]float64{52, 1, 25}
	if err := s.a.m.Teleport(p, to); err != nil {
		t.Fatalf("teleport: %v", err)
	}
	var got []*world.EntityUpdate
	for i := 0; i < 20; i++ {
		drive(0.016, nil)
		got = append(got, s.a.m.RemoteMovements(p)...)
	}
	there := 0
	for _, u := range got {
		if u.Entity != p.body || u.Movement == nil {
			continue
		}
		at := u.Movement.Position
		if math.Hypot(at[0]-to[0], at[2]-to[2]) < 0.05 && u.Movement.Break != breakBefore {
			there++
		}
	}
	if there == 0 {
		t.Fatalf("the owner got no record of its body at %v with a raised break counter (%d records of the body in %d updates)", to, countBody(got, p.body), len(got))
	}
	if (correctionPlayer{p}).ServerMoves() {
		t.Error("the teleport's window did not close after its record went")
	}
}

func countBody(us []*world.EntityUpdate, body uint32) int {
	n := 0
	for _, u := range us {
		if u.Entity == body && u.Movement != nil {
			n++
		}
	}
	return n
}
