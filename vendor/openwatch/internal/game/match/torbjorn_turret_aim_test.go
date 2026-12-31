// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/world"
)

// Catches: Torbjörn's turret whose head never turned to what it shot (user, 2026-11-01). The stock client takes the weapon aim
// of a pawn whose AI controller has the fire control (component 70) from the aim points of the pawn's movement state
// , and finds the controller through its possession slots (component 44
// the pawn's component 43, STUConfigVarGetEntityController, set by 44's update listener alone); the turret's controller
// 012B was never created on the clients and its records carried no points. Torbjörn's client must get the controller's create
// and then an update naming component 44, and the turret's
// records one point per fire-control entry (012B lists two) pointing at the enemy 6 m ahead while it fires. Fails without
// entities.Entity.possessionComponent (and the shown controller) or match.madeAimPoints.
func TestTorbjornsTurretTellsTheClientWhereItAims(t *testing.T) {
	t.Parallel()
	var controller uint32
	created, aimed := false, false
	var worst, worstYaw float64
	dead, acking := false, false
	turret, _, _, lost := torbScene(t, 5, func(s *scene, e *entities.Entity, at float64) {
		torb, foe := s.order[0], s.order[1]
		if !acking { // the controller's 44 waits for Torbjörn's client to have the turret's first statescript frame
			s.a.ackDelay(torb, pingTrip, nil)
			acking = true
		}
		if e == nil {
			return
		}
		for _, x := range s.madeAll() {
			if x.Pawn == e.ID {
				controller = x.ID
			}
		}
		made := false // the controller's create, which its 44 update follows
		for _, u := range s.a.boxes[torb].entities {
			if u.Entity != controller || controller == 0 || u.Build == nil {
				continue
			}
			r, err := u.Build(0)
			switch {
			case err != nil:
			case u.Op == world.OpCreate:
				made = r.Definition&0xFFFF == 0x012B
			case u.Op == world.OpUpdate && made && slices.Contains(r.Declared, 44):
				created = true
			}
		}
		if at < 3 { // built and engaged from about 2.5 s on (the build heal; TestTorbjornsTurretShootsAnEnemyInRange)
			return
		}
		for _, u := range s.a.m.RemoteMovements(torb) {
			if u.Entity != e.ID || u.Movement == nil {
				continue
			}
			aim := u.Movement.Aim
			if aim.Count != 2 {
				t.Fatalf("at %.1f s the turret's record carries %d aim points, want 2 (its controller's fire-control entries)", at, aim.Count)
			}
			to := foe.mover.Position
			want := [3]float64{to[0] - e.Position.X, 0, to[2] - e.Position.Z}
			n := math.Hypot(want[0], want[2])
			d := aim.Points[0]
			flat := math.Hypot(d[0], d[2])
			if n == 0 || flat == 0 {
				t.Fatalf("at %.1f s aim %v toward %v", at, d, want)
			}
			off := math.Acos(math.Max(-1, math.Min(1, (d[0]*want[0]+d[2]*want[2])/(n*flat)))) * 180 / math.Pi
			worst = math.Max(worst, off)
			aimed = true
			// The head: the updater's yaw and pitch are the aim in the turret's own frame.
			pose := u.Movement.Pose
			if !pose.Present {
				t.Fatalf("at %.1f s the turret's record carries no aim pose", at)
			}
			wantYaw := math.Remainder(math.Atan2(want[0], want[2])-e.Yaw, 2*math.Pi) / math.Pi
			worstYaw = math.Max(worstYaw, math.Abs(math.Remainder(float64(pose.Yaw)-wantYaw, 2)))
			dead = dead || pose.Dead
		}
	})
	if turret == nil || lost <= 0 {
		t.Fatalf("no turret firing at the enemy (turret %v, enemy lost %g)", turret != nil, lost)
	}
	if !created {
		t.Errorf("Torbjörn's client got no create of the turret's controller %08X followed by its possession slots (44)", controller)
	}
	if !aimed {
		t.Fatalf("Torbjörn's client got no movement record of the turret while it fired")
	}
	if worst > 5 {
		t.Errorf("the turret's aim point was up to %.1f degrees off the enemy, want toward it", worst)
	}
	if worstYaw*180 > 5 {
		t.Errorf("the turret's head was told to turn up to %.1f degrees off the enemy", worstYaw*180)
	}
	if dead {
		t.Errorf("a firing turret's pose says it is dead: the client then plays a plain clip, not the aim grid")
	}
}
