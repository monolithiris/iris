// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/runtime"
)

// s151 (user, live 7cc6ed57, match 86D2): a bot Baptiste's Immortality Field was shot down (made entity 29A9 "died", then
// "went: it died") while it played 0x1763 on Bastion (1762 n14, the play state STUStatescriptStatePlayScript on its TrackTargets list #375).
// The field's statescript went with n14 still on, and a play state let go of nothing when its component was released, so
// 0x1763 (its StateUnkillable floor, 10% of most) stayed on Bastion: the user's client drew the field's effect on him and
// his health stopped at 30 of 300 eight times over the next three minutes, until his body went at the round's reset.
// Catches: a play (or per-target) state whose entity goes while it is on leaving what it played on other entities.
func TestS151ShotDownImmortalityFieldEndsItsPlayOnTeammates(t *testing.T) {
	t.Parallel()
	x := s73New(t, "Baptiste", false)
	x.play(0.05, input{buttons: btnAbility2, pitch: 4000})
	x.idle(1.2)
	if !runsGraph(x.ally, 0x1763) {
		t.Fatal("the field's 0x1763 never began on the teammate 6 m ahead")
	}
	shot, died := false, false
	for _, e := range x.madeAll() {
		if e.Definition&0xFFFF != 0x29A9 || e.Gone() {
			continue
		}
		at := [3]float64{e.Position.X, e.Position.Y + 0.3, e.Position.Z}
		yaw, pitch := aimFromEye(x.foe, at)
		for i := 0; i < 250 && !e.Died() && !e.Gone(); i++ {
			x.drive(0.016, actor{x.me, steady(input{})}, actor{x.ally, steady(input{})},
				actor{x.foe, steady(input{buttons: btnPrimary, held: true, yaw: yaw, pitch: pitch})})
			x.s73Ack()
		}
		shot, died = true, e.Died()
		for i := 0; i < 60 && !e.Gone(); i++ {
			if i%5 == 0 {
				t.Logf("after death +%d ticks: n14 on %v, 1763 on teammate %v", i, e.Component() != nil && s151N14On(e.Component()), runsGraph(x.ally, 0x1763))
			}
			x.idle(0.016)
		}
		break
	}
	if !shot || !died {
		t.Fatalf("the field was not shot down (found %v, died %v)", shot, died)
	}
	x.idle(1.5) // past "went: it died" (0.5 s), well inside the field's 5 s life
	if runsGraph(x.ally, 0x1763) {
		t.Error("the shot-down field's 0x1763 still runs on the teammate (server)")
	}
	for vi, v := range x.views {
		if v.Instance(x.ally.body, 0x1763) != 0 {
			t.Errorf("client %d still has the shot-down field's 0x1763 on the teammate", vi)
		}
	}
}

// n14On says whether the field's play state 1762 n14 is on.
func s151N14On(c interface {
	StatesOf(string) []*runtime.State
}) bool {
	for _, st := range c.StatesOf("STUStatescriptStatePlayScript") {
		if st.Active && st.Inst.Graph.Index == 0x1762 {
			return true
		}
	}
	return false
}

// Catches: a field that goes while its play state 1762 n14 is on (destroyed by another entity, its round's end) leaving its
// 0x1763 on the teammates it played on: a play state's component released must let go of its plays, as its end does (s151).
func TestS151FieldGoneWithItsPlayOnEndsThePlay(t *testing.T) {
	t.Parallel()
	x := s73New(t, "Baptiste", false)
	x.play(0.05, input{buttons: btnAbility2, pitch: 4000})
	x.idle(1.2)
	if !runsGraph(x.ally, 0x1763) {
		t.Fatal("the field's 0x1763 never began on the teammate 6 m ahead")
	}
	gone := false
	for _, e := range x.madeAll() {
		if e.Definition&0xFFFF == 0x29A9 && !e.Gone() {
			if !s151N14On(e.Component()) {
				t.Fatal("1762 n14 is not on while the field plays 0x1763")
			}
			x.a.m.madeSet().DestroyEntity(x.me.body, e.ID)
			gone = true
		}
	}
	if !gone {
		t.Fatal("no field")
	}
	x.idle(0.5)
	if runsGraph(x.ally, 0x1763) {
		t.Error("the gone field's 0x1763 still runs on the teammate (server)")
	}
	for vi, v := range x.views {
		if v.Instance(x.ally.body, 0x1763) != 0 {
			t.Errorf("client %d still has the gone field's 0x1763 on the teammate", vi)
		}
	}
}
