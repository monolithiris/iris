// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/runtime"
)

// Meteor Strike's 0xC51 n109 (state 59, a BooleanSwitch on STUConfigVarIsAboveKillVolume, the barred way 50 m down from the body) goes in his
// owner frames from the frame it begins in (C51 n68's finish, n81 -> n149). Not sent, the owner's client took it off at every
// C = 1 frame and its replay began it again: LIVE 2026-11-14 18:47 (state trace, ult on Workshop Expanse), the server ran n109
// from 1996 / 2019 on and sent nothing of it, and the client logged i4n99 1/0 at the CmFD of the begin, an ss_same row at 0 ms,
// an ss_rollback at 100,15,0.01. The query reads the body's place and the map's barred volumes, both the client's
// (driver.TrustedNative).
func TestTheMeteorsBarredWaySwitchGoesInHisOwnerFrames(t *testing.T) {
	const barred = 59
	s := newSceneTuned(t, [2]int{1, 2}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 2})) },
		sceneHero{"Doomfist", heroNamed(t, "Doomfist"), 0}, sceneHero{"A", tankHero, 1})
	df, a := s.order[0], s.order[1]
	s.placeFrom(df, df, [3]float64{0, 0, 30})
	s.placeFrom(a, df, [3]float64{0, 0, 8})
	idle := actor{a, steady(input{held: true})}
	s.drive(0.5, actor{df, steady(input{held: true})}, idle)
	if _, err := s.a.m.FillUltimate(df, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.05, actor{df, steady(input{held: true, buttons: btnUltimate})}, idle)
	for i := 0; i < 60; i++ {
		s.drive(0.016, actor{df, steady(input{held: true})}, idle)
		var meteor *runtime.Instance
		for _, each := range df.bodyScript.Comp.Instances() {
			if each.Graph != nil && each.Graph.Index == 0xC51 {
				meteor = each
			}
		}
		if meteor == nil || meteor.State(barred) == nil || !meteor.State(barred).Active {
			continue
		}
		st, ok := df.bodyScript.Snapshot().States.Get(driver.StateKey{meteor.ID, barred})
		if !ok || !st.Active {
			t.Fatalf("frame %d: n109 is on and his owner frame has it %v (sent %v)", meteor.Comp.Frame, st.Active, ok)
		}
		return
	}
	t.Fatal("n109 never began in the ascent")
}
