// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/correction"
	"openwatch/internal/game/guidname"
)

// The own body's create carries the world-frame flag, so the client keeps the velocity and the orientation of its state in the world
// on a carrier; without it the view turned by a carrier's node at a boarding.
func TestTheOwnBodysCreateCarriesTheWorldFrameFlag(t *testing.T) {
	t.Parallel()
	a := newBench(t, practice([2]int{1, 1}))
	p := a.join(1, "Player", 0)
	a.spawn(p)
	if got := p.pose().Flags; got&correction.WorldFrameFlag == 0 {
		t.Fatalf("the own body's create has flags %#x, want the world-frame flag %#x in them", got, correction.WorldFrameFlag)
	}
}

// The own body's create carries the spring steps of its mover's offsets (0 m at a new body), as every record does: at 0 steps the
// client read the bottom of the range, -2.5 m, and every hero's first walked record after the create sank to the floor under the
// Range's spawn floor (Lúcio 0.74 m under the record).
func TestTheOwnBodysCreateSpringStepsDecodeToTheMoversOffset(t *testing.T) {
	t.Parallel()
	for _, hero := range []uint64{guidname.HeroLucio, guidname.HeroAna, guidname.HeroReinhardt} {
		a := newBench(t, practice([2]int{1, 1}))
		p := a.join(1, "Player", 0)
		a.spawn(p)
		a.pick(p, hero)
		a.run(2)
		p.NewBody() // a body as its create finds it: a mover that has not stepped
		spring, second, _ := p.mover.Springs()
		got := p.mover.SpringOffsets(p.pose().Spring)
		step := 4.5 / 32768 // more than the widest range's step
		if math.Abs(got[0]-spring) > step || math.Abs(got[1]-second) > step {
			t.Errorf("hero %#x: the create's spring steps %v decode to %v m, want the mover's %v %v m", hero, p.pose().Spring, got, spring, second)
		}
	}
}
