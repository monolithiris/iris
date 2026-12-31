// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/correction"
)

// Catches: D.Va's own records held back while the controls wait to go to her mech. The mech is made where she stands and is
// a body pet no one drives yet, so it is among her obstacles (petObstacles), and its capsule overlaps hers: her state was
// NearBody and the corrector of a networked server (ModeAlways) sent nothing in those frames, though her character collision
// is off in the riding branch (0x26A n5) and no contact of hers could differ from her client's. LIVE 2026-11-14 matrix rows
// (Symmetra, then D.Va; lead 1): 287-1105 move_mismatch rows a row on the mech (touch flag 0x20000), 4-7 with the records.
func TestDVasOwnRecordsGoOnWhileTheControlsWaitForHerMech(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	dva, sym := heroGUID(t, deps, "D.Va"), heroGUID(t, deps, "Symmetra")
	always := bodyscript.NewSettings(func(name string) string {
		if name == bodyscript.EnvCorrection {
			return string(correction.ModeAlways)
		}
		return ""
	})
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Settings.Corrector = correction.New(always) }, sceneHero{"Alpha", sym, 0})
	a := s.order[0]
	box := s.a.boxes[a]
	acked := 0
	tick := func() (own bool) {
		s.drive(0.016, actor{a, steady(input{})})
		for _, u := range s.a.m.RemoteMovements(a) {
			own = own || u.Entity == a.body
		}
		for ; acked < len(box.entities); acked++ {
			if u := box.entities[acked]; u.Stream != nil {
				if arrived, ok := u.Stream.(interface{ Arrived(int) }); ok {
					arrived.Arrived(u.ChunkLast)
				}
			}
		}
		return own
	}
	for range 30 {
		tick()
	}
	s.a.m.SwitchHero(a, dva)
	sent, pending := false, 0
	for i := 0; i < 60 && a.driven() == nil; i++ {
		own := tick()
		if a.pending == nil || a.mover.Values().CharacterCollision != 0 {
			continue // with her collision on (her client has none of her states yet: unseen) she meets the mech as her client does
		}
		pending++
		if sent && !own {
			t.Fatalf("pending frame %d: no record of her own body (collision %d)", i, a.mover.Values().CharacterCollision)
		}
		sent = sent || own
	}
	if pending == 0 || !sent {
		t.Fatalf("no pending frame with her records (pending %d, sent %v)", pending, sent)
	}
}
