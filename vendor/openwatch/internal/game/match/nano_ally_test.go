// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/gamehost"
)

// Catches: Ana's Nano Boost never reaching a teammate. Graph 0x0B9E is the ultimate (not the sleep dart): the ultimate press,
// the aim ray n112 and the primary-fire confirm n89 (logical button 20) begin the stack n40, and n33 (STUStatescriptStateApplyAura "Apply an
// effect to targets", #8070) applies aura 0x04A..269, whose graph m_auraScript is 0x0B9F, to the teammate. The status sweep's
// "B9F never" came from never pressing the ultimate at an ally, not from a server gap.
func TestNanoBoostStartsItsStatusGraphOnATeammate(t *testing.T) {
	t.Parallel()
	var ana uint64
	for _, h := range testDeps(t).Spawnable.All() {
		if h.Name == "Ana" && !h.NPC {
			ana = h.GUID
		}
	}
	if ana == 0 {
		t.Skip("no Ana in the data")
	}
	library := floorLibrary(t, practice([2]int{1, 1}))
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", ana, 0})
	p := s.order[0]
	b := spawnBotOf(t, s, p, chargeHero, gamehost.BotOptions{Team: gamehost.BotSelf})
	s.drive(1, actor{p, steady(input{})})
	dx, dz := b.mover.Position[0]-p.mover.Position[0], b.mover.Position[2]-p.mover.Position[2]
	yaw := wrapYaw(int(math.Round(math.Atan2(dx, dz) * 65536 / (2 * math.Pi))))
	if _, err := s.a.m.FillUltimate(p, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.2, actor{p, steady(input{yaw: yaw, pitch: 400})})
	s.drive(0.05, actor{p, steady(input{buttons: btnUltimate, held: true, yaw: yaw, pitch: 400})})
	for i := 0; i < 120; i++ {
		in := input{yaw: yaw, pitch: 400}
		if i >= 10 && i < 13 {
			in.buttons = btnPrimary
		}
		s.drive(0.016, actor{p, steady(in)})
		if runsGraph(b, 0xB9F) {
			return
		}
	}
	t.Fatalf("Nano Boost at a teammate %.1f m ahead: the teammate never runs 0x0B9F", math.Hypot(dx, dz))
}
