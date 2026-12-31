// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

// rowHero is the hero a client's team list row shows for another player: 288B n18's m_hero over his entity #3179,
// (#940 != 0) ? #940 : (#2114 ? #13161 : 0), where 0 is the "still choosing" question mark.
func rowHero(view *clientview.Client, other *Player) uint64 {
	guid := func(id int) uint64 {
		if a, ok := view.Var(other.entity, 0, id).(expr.Asset); ok {
			return a.GUID
		}
		return 0
	}
	if hero := guid(heroselect.CurrentHero); hero != 0 {
		return hero
	}
	if expr.Truthy(view.Var(other.entity, 0, heroselect.Picked)) {
		return guid(heroselect.PickedHero)
	}
	return 0
}

// A teammate's lock in the assemble shows on the team list at once: his row on the other client names his hero (the
// pick, #2114 and #13161 of his entity, as his controller's graph holds them), not the question mark until the bodies come
// at the assemble's end. A re-pick moves the row, and after the assemble the row names the hero he plays. Before, the
// row stayed a question mark through the whole assemble (live, a group of two in Play vs AI). A client of the other team
// is not told the pick before the body is out.
func TestATeammatesLockInTheAssembleShowsOnHisTeamListRow(t *testing.T) {
	t.Parallel()
	for _, tc := range lockCases() {
		if tc.name != "quick play" && tc.name != "role queue" {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, _ := tc.make(t)
			var ps []*Player
			var views []*clientview.Client
			for i, name := range []string{"Ann", "Bob", "Cid"} {
				p := a.add(gamehost.PlayerSpec{Account: uint64(i + 1), Name: name, Team: i / 2, Role: tc.role[i]})
				box := &testBox{clock: &a.tick, stock: stockChecker(a.t, a.m.deps.Graphs), mapGUID: a.m.maps.MapGUID, t: a.t}
				p.Attach(box)
				a.boxes[p] = box
				ps = append(ps, p)
				views = append(views, viewOf(t, a, p))
				a.ackDelay(p, 2, nil)
				a.spawn(p)
			}
			ann, bob, cid := ps[0], views[1], views[2]
			if _, timed := a.m.modePlay.mode.Seconds(); !timed || modeStage(a) != 1 {
				t.Skipf("no timed assemble (stage %d)", modeStage(a))
			}
			a.run(1)
			if got := rowHero(bob, ann); got != 0 {
				t.Fatalf("before Ann's pick Bob's row for her shows %X, want the question mark", got)
			}
			a.pick(ann, chargeHero)
			a.run(2)
			if ann.hasBody {
				t.Fatal("Ann has a body in the assemble: the case tests nothing")
			}
			if got := rowHero(bob, ann); got != chargeHero {
				t.Errorf("after Ann's lock in the assemble Bob's row for her shows %X, want %X", got, uint64(chargeHero))
			}
			if got := rowHero(cid, ann); got != 0 {
				t.Errorf("Cid, on the other team, is told Ann's pick %X before her body is out", got)
			}
			other := uint64(guidname.HeroSoldier76)
			if tc.role[0] == 2 {
				other = guidname.HeroWinston
			}
			a.pick(ann, other)
			a.run(2)
			if got := rowHero(bob, ann); got != other {
				t.Errorf("after Ann's re-pick Bob's row for her shows %X, want %X", got, other)
			}
			if left, ok := a.m.modePlay.mode.Seconds(); ok {
				a.run(left + 2)
			}
			a.run(3)
			if !ann.hasBody {
				t.Fatal("Ann has no body after the assemble")
			}
			if got := rowHero(bob, ann); got != other {
				t.Errorf("after the assemble Bob's row for Ann shows %X, want the hero she plays %X", got, other)
			}
		})
	}
}
