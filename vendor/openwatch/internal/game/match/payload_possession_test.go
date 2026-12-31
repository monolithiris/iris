// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

func TestThePayloadTracksTheDuplicateEchoControls(t *testing.T) {
	t.Parallel()
	run := newCartRunHeroes(t, 7, func(d *Deps) { d.Settings.NoViewerFrames = false },
		[]uint64{guidname.HeroEcho, guidname.HeroGenji, guidname.HeroTracer})
	a := run.a
	echo, enemy := run.players[run.attack][0], run.players[run.def][1]
	s := &scene{t: t, a: a, frames: map[*Player]uint32{}, acked: map[*Player]int{}}
	view := viewOf(t, a, echo)
	run.set(0, 0)
	run.tick(62)
	at, _, _ := run.cart.Pose()
	relocate := func(entity uint32, dz float64) {
		a.m.teleportOther(entity, expr.Vec3{X: at[0], Y: at[1] + 1, Z: at[2] + dz})
	}
	for _, side := range run.players {
		for _, player := range side {
			if player != echo && player != enemy {
				relocate(player.body, 40)
			}
		}
	}
	relocate(echo.body, -20)
	relocate(enemy.body, -14)
	if _, err := a.m.FillUltimate(echo, 1); err != nil {
		t.Fatal(err)
	}
	stand := []actor{{echo, steady(input{})}, {enemy, steady(input{})}}
	s.drive(0.20, stand...)
	s.drive(0.05, actor{echo, steady(input{buttons: btnUltimate})}, stand[1])
	for i := 0; i < 140 && (echo.driven() == nil || echo.handingOver()); i++ {
		s.drive(0.016, stand...)
	}
	drive := echo.driven()
	if drive == nil || echo.handingOver() {
		t.Fatal("Echo did not take control of her Duplicate")
	}
	copyID := drive.pet.ID
	if got := a.m.controlledOf(echo); got != copyID {
		t.Fatalf("Echo's controlled slot is %#x, want %#x", got, copyID)
	}
	for _, read := range []struct {
		name string
		list func(bool) []uint32
	}{
		{"mode", modeFacts{a.m}.PlayerBodies},
		{"object", objectHost{a.m}.PlayerBodies},
		{"made entity", madeHost{a.m}.PlayerBodies},
	} {
		if got := read.list(false); !slices.Contains(got, copyID) || slices.Contains(got, echo.body) {
			t.Errorf("%s current-body list = %08X, want the controlled copy %08X in place of %08X", read.name, got, copyID, echo.body)
		}
		// Duplicate's control state makes the copy primary too (0x19EB n3 m_becomePrimary, nodes.possessPrimary)
		if got := read.list(true); !slices.Contains(got, copyID) || slices.Contains(got, echo.body) {
			t.Errorf("%s primary-body list = %08X, want the primary copy %08X in place of %08X", read.name, got, copyID, echo.body)
		}
	}
	relocate(enemy.body, -20)
	before, beforeTime := run.cart.Distance(), echo.Stats().Value(guidname.StatObjectiveTime)
	for range 90 {
		at, _, _ = run.cart.Pose()
		drive.mover.Relocate([3]float64{at[0], at[1] + 1, at[2]})
		s.drive(0.016, stand...)
	}
	if echo.driven() == nil || echo.driven().pet.ID != copyID {
		t.Fatal("Echo stopped driving the copy during the push")
	}
	if got := run.cart.Distance(); got <= before+0.5 {
		t.Errorf("payload moved %.2f with the copy in range, want more than 0.5", got-before)
	}
	if got := echo.Stats().Value(guidname.StatObjectiveTime); got <= beforeTime+0.5 {
		t.Errorf("Echo gained %.2f s of Objective Time, want more than 0.5 s", got-beforeTime)
	}
	const cartGraph = 0x1225
	if got := expr.Entities(view.Var(run.cart.Entity(), cartGraph, cartAttackers)); !slices.Equal(got, []uint32{copyID}) {
		t.Errorf("viewer payload attacker list = %08X, want the controlled copy %08X", got, copyID)
	}
}
