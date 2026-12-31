// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/jamcodec"
)

func TestMatchSendsAScoredActionPopupOnlyToItsPlayer(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{2, 0}), nil)
	player := a.join(1, "Owner", 0)
	teammate := a.join(2, "Ally", 0)
	own, other := a.boxes[player], a.boxes[teammate]
	before := len(own.sent)
	otherBefore := len(other.sent)
	a.m.scoreFire(player.entity, 0x0D80000000002068, 10)
	if len(own.sent) != before+1 || len(other.sent) != otherBefore {
		t.Fatalf("the owner got %d new messages and the teammate got %d", len(own.sent)-before, len(other.sent)-otherBefore)
	}
	popup := own.sent[before]
	if popup.id != messages.PopupMessageID || jamcodec.UintAt(popup.value, "+0x78") != 10 ||
		jamcodec.UintAt(popup.value, "+0x80") != 0x0DE0000000001C5C || player.fire.Score() != 10 {
		t.Fatalf("message %d %+v, fire score %v", popup.id, popup.value, player.fire.Score())
	}
}

func TestDestroyingAnEnemyTranslocatorSendsItsEntityEliminationNotice(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = stageLibrary(t, practice(sizes)) },
		sceneHero{"Sombra", sombraGUID(t), 0}, sceneHero{"Shooter", guidname.HeroSoldier76, 1})
	owner, shooter := s.order[0], s.order[1]
	s.placeFrom(shooter, owner, [3]float64{6, 0, 0})
	s.drive(0.016, actor{owner, steady(input{buttons: zBtnE})}, actor{shooter, steady(input{})})
	s.drive(2, actor{owner, steady(input{})}, actor{shooter, steady(input{})})
	beacon := beaconOf(s)
	if beacon == nil || beacon.Master != owner.entity {
		t.Fatalf("the throw made no Translocator owned by %08X: %v", owner.entity, beacon)
	}
	shooter.mover.Relocate([3]float64{beacon.Position.X + 3, beacon.Position.Y, beacon.Position.Z})
	s.a.run(0.1)
	yaw, pitch := symAimAt(s.a, shooter, [3]float64{beacon.Position.X, beacon.Position.Y + 0.1, beacon.Position.Z})
	box := s.a.boxes[shooter]
	before := len(box.sent)
	for range 62 {
		if beacon.Died() {
			break
		}
		s.drive(0.016, actor{owner, steady(input{})}, actor{shooter, steady(input{buttons: 1, yaw: yaw, pitch: pitch})})
	}
	if !beacon.Died() {
		t.Fatal("the shooter did not destroy the Translocator")
	}
	var named, generic int
	for _, message := range box.sent[before:] {
		switch message.id {
		case messages.KillNoticeID:
			if jamcodec.UintAt(jamcodec.MessageAt(message.value, "+0x84"), "+0x0") == uint64(beacon.ID) && message.value["+0x89"] == false {
				if jamcodec.UintAt(message.value, "+0x88") == 0 {
					t.Error("the named pet elimination carries no On Fire points")
				}
				named++
			}
		case messages.PopupMessageID:
			if jamcodec.UintAt(message.value, "+0x80") == 0x0DE0000000001C58 {
				generic++
			}
		}
	}
	if named != 1 || generic != 0 {
		t.Fatalf("destroyed Translocator %08X: %d named elimination notices, %d generic pet popups", beacon.ID, named, generic)
	}
}
