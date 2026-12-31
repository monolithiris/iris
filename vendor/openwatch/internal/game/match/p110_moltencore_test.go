// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
)

// Catches: Molten Core's pools dealing no damage over time (live 2026-11-03, match A253: "Torb ult does no damage over time").
// The ultimate's volley (16DA n36) lands as the pool 003:2903 (graph 16DD), whose ApplyAura n10 puts 04A:030C on each foe its
// TrackTargets n1 finds; the aura's graph 16DE begins on 0x0F (n2 -> n5) its two lasting ModifyHealth states n3 and n4 (160 and
// 90 a second, m_instigator #27: the aura's owner, its sender, the pool). The pool has no pools of its own, so the credit's walk
// up the makers (combat.creditOf) found no master through the pets alone: the damage had no player behind it and was dropped.
// A foe standing where the core lands takes the impact (25) and then burns: n3's 160 a second alone, since n4's 90 reaches armour
// only (m_affectsArmor 1, m_affectsHealth and m_affectsShields 0: combat.statePools) and Reaper has none; three updates of
// 13 ticks in the window give about 100.
func TestMoltenCoresPoolBurnsAFoeStandingInIt(t *testing.T) {
	t.Parallel()
	game := practice([2]int{1, 1})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}, acked: map[*Player]int{}}
	torb := s.a.join(1, "Torbjorn", 0)
	foe := s.a.join(2, "Reaper", 1)
	s.order = append(s.order, torb, foe)
	s.a.spawn(torb)
	s.a.spawn(foe)
	s.a.pick(torb, guidname.HeroTorbjorn)
	s.a.pick(foe, guidname.HeroReaper)
	idle := func(seconds float64, buttons int) {
		s.drive(seconds, actor{torb, steady(input{buttons: buttons})}, actor{foe, steady(input{})})
	}
	idle(1, 0)
	outOfSpawnRoom(torb)
	idle(0.2, 0)
	here := torb.mover.Position
	foe.mover.Relocate([3]float64{here[0], here[1], here[2] + 10})
	if _, err := s.a.m.FillUltimate(torb, 1); err != nil {
		t.Fatal(err)
	}
	idle(0.2, 0)
	idle(1, btnUltimate)
	before := benchHealthOf(s.a, foe)
	idle(0.05, btnPrimary) // the core goes
	for frame := 0; frame < 30 && benchHealthOf(s.a, foe) == before; frame++ {
		idle(0.016, 0)
	}
	atImpact := benchHealthOf(s.a, foe)
	if lost := before - atImpact; lost != 25 {
		t.Fatalf("the foe lost %v on impact, want 25", lost)
	}
	idle(1.5, 0)
	if lost := before - benchHealthOf(s.a, foe); lost < 115 {
		t.Fatalf("1.5 s after the core landed at his feet the foe lost %v, want the impact (25) and more than 90 burning", lost)
	}
}
