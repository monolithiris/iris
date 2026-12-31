// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/world"
)

// Catches: Mei's icicle (0x5E6 n40, stick block, hold 3 s, no explosion) playing a burst where it stuck 3 s after the impact (live
// run me1 2026-11-02, gone without): the server's finished state in the copy's destroy, which the client's copy does not need, as it
// finishes itself at its let-go frame. A destroy after the hold carries no state: no finished state, and no release (which plays one more explosion).
func TestAStuckProjectileFinishedByItsHoldGetsNoFinishedState(t *testing.T) {
	t.Parallel()
	var mei uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Mei" {
			mei = h.GUID
		}
	}
	library := modelFloorLibrary(t, practice([2]int{1, 1}))
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", mei, 0})
	a := s.order[0]
	look := input{pitch: 9000}
	s.drive(0.5, actor{a, steady(look)})
	box := a.out.(*reelTap).out.(*testBox)
	queued := len(box.entities)
	s.drive(0.05, actor{a, steady(input{buttons: 0x02, held: true, pitch: 9000})})
	s.drive(4.5, actor{a, steady(look)})
	destroys, finished := 0, 0
	for _, u := range box.entities[queued:] {
		if u.Op == world.OpDestroy {
			destroys++
			if u.Ch2 != nil {
				finished++
			}
		}
	}
	if destroys == 0 {
		t.Fatal("no copy of the icicle was destroyed within 4.5 s of the shot")
	}
	if finished != 0 {
		t.Fatalf("%d of %d destroys carry a finished state", finished, destroys)
	}
}
