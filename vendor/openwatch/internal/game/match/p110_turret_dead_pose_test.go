// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/entities"
)

// Catches: a dead Torbjörn's turret (004:28B7) whose movement record never said it was dead. Its blend set 0x996 has the aim
// updater (STUAnimParamUpdater_Turret): the client's getter answers category 0x0280000000000004 for parameter 0x8A, the byte
// +0x28 that the updater sets from the pose's third number, and the set's root item (uniqueID 78, category 004) is
// the turret's break. madeAimPose sent only the aim (and nothing once the pawn stopped aiming), so the dead turret stood
// intact (runs 20261103-183940 and -190106). Fails without madeAimPose's Dead.
func TestADeadTurretsRecordSaysItIsDead(t *testing.T) {
	t.Parallel()
	var built *entities.Entity
	dead, alive := false, false
	torbSceneThenButton(t, 7, func(s *scene, e *entities.Entity, at float64) {
		if at == 5 {
			built = e
		}
		if built == nil {
			return
		}
		viewer := s.order[0]
		for _, u := range s.a.m.madeMovements(viewer, s.a.m.standingTurn(viewer), nil) {
			if u.Entity != built.ID || u.Movement == nil || !u.Movement.Pose.Present {
				continue
			}
			if built.Died() && u.Movement.Pose.Dead {
				dead = true
			}
			if !built.Died() && u.Movement.Pose.Dead {
				alive = true
			}
		}
		for _, p := range s.a.m.placed {
			if last, ok := p.sent[built.ID]; ok && built.Died() && last.Pose.Dead {
				dead = true
			}
		}
	}, 5.5, btnInteract)
	if built == nil {
		t.Fatal("no turret stood after 5 s")
	}
	if !built.Died() {
		t.Fatalf("the turret %08X outlived Interact", built.ID)
	}
	if alive {
		t.Fatal("a living turret's record said it was dead")
	}
	if !dead {
		t.Fatal("the dead turret's movement record never said it was dead (pose Dead, parameter 0x8A)")
	}
}
