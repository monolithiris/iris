// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
)

// Catches (issue 697): Pharah's rocket telling its victim contact set 0, with which the victim's client plays no impact. Her launcher
// 0x0023 n8 names no projectile entity, so the client takes its default, 0x0400000000000033, which the graph data did not hold. A
// direct hit names that definition's m_contactSet, 0x245, and the blast its m_explosionGetHitContactSet, 0x15.
func TestPharahsRocketTellsItsVictimItsContactSets(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) { d.Bots = &bots.Table{}; d.Collision = beamFloor(t) })
	s, other := a.join(1, "Pharah", 0), a.join(2, "Other", 1)
	a.spawn(s)
	a.spawn(other)
	a.pick(s, heroNamed(t, "Pharah"))
	a.pick(other, guidname.HeroReaper)
	a.run(1)
	outOfSpawnRoom(s)
	here := s.mover.Position
	other.mover.Relocate([3]float64{here[0], here[1], here[2] + 6})
	a.play(s, 0, 0.2)
	box := a.boxes[other]
	box.sent = nil
	a.aimed(s, btnPrimary, 0, 1)
	a.play(s, 0, 1)
	var sets []any
	for _, m := range box.sent {
		if m.id == combat.TakenNotice {
			sets = append(sets, m.value["+0xCA"])
		}
	}
	if len(sets) != 2 || !slices.Contains(sets, any(uint64(0x245))) || !slices.Contains(sets, any(uint64(0x15))) {
		t.Fatalf("the victim's 25000s name the contact sets %v, want 0x245 for the direct hit and 0x15 for the blast", sets)
	}
}
