// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// s116 (user report: "Defense Matrix doesn't eat ultimates: the kill feed shows the eat, but the ult goes through"): an ultimate's
// projectile fired into D.Va's held Defense Matrix is taken (the deflection, whose event feeds the kill feed) and must end there.
// combat.deflected's removal ran landed: its leave made the volley's landing entity where it was eaten (Graviton Surge's field,
// 0x3E2, beside the eaten 0x8CE) and its flight end told the projectile's graph that it had landed.
//
// Catches: an eaten Graviton Surge that still opens its field; without the matrix the field opens (the setup reaches the mech).
func TestS116DefenseMatrixEatsGravitonSurge(t *testing.T) {
	t.Parallel()
	const field = guidname.EntityGravitonSurge
	run := func(t *testing.T, matrix bool) int {
		s, dva, zarya := mechVersus(t, heroGUID(t, testDeps(t), "Zarya"))
		s.placeFrom(zarya, dva, [3]float64{0, 0, 8})
		fields := func() int {
			n := 0
			for _, e := range s.a.m.made.Entities() {
				if !e.Gone() && e.Definition == field {
					n++
				}
			}
			return n
		}
		if _, err := s.a.m.FillUltimate(zarya, 1); err != nil {
			t.Fatal(err)
		}
		mine := input{held: true}
		if matrix {
			mine.buttons = 0x02 // Defense Matrix, held
		}
		s.drive(0.3, actor{dva, steady(mine)}, actor{zarya, steady(input{yaw: 32768})})
		s.drive(0.05, actor{dva, steady(mine)}, actor{zarya, steady(input{buttons: btnUltimate, yaw: 32768})})
		most := 0
		for i := 0; i < 100; i++ {
			s.drive(0.02, actor{dva, steady(mine)}, actor{zarya, steady(input{yaw: 32768})})
			most = max(most, fields())
		}
		return most
	}
	t.Run("Open", func(t *testing.T) {
		t.Parallel()
		if n := run(t, false); n == 0 {
			t.Fatal("Zarya's Graviton Surge opened no field at the open mech: the setup misses")
		}
	})
	t.Run("Matrix", func(t *testing.T) {
		t.Parallel()
		if n := run(t, true); n != 0 {
			t.Errorf("the Graviton Surge eaten by Defense Matrix still opened %d field(s)", n)
		}
	})
}
