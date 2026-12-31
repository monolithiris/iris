// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/jamcodec"
)

func TestBreakingOrisasBarrierShowsDamageWithoutAnElimination(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice(sizes)) },
		sceneHero{"Orisa", guidname.HeroOrisa, 0}, sceneHero{"Soldier", guidname.HeroSoldier76, 1})
	orisa, soldier := s.order[0], s.order[1]
	s.placeFrom(orisa, orisa, [3]float64{0, 0, 30})
	s.placeFrom(soldier, orisa, [3]float64{0, 0, 6})
	s.drive(0.8, actor{orisa, steady(input{buttons: btnAbility2, pitch: 4500})})
	var barrier *entities.Entity
	for _, e := range bodiesMade(s.a.m) {
		if e.Definition == guidname.EntityOrisaBarrier {
			barrier = e
			break
		}
	}
	if barrier == nil {
		t.Fatal("Orisa's cast did not make her Protective Barrier")
	}
	pools := barrier.PoolsNow()
	barrierHealth := uint64(pools[0] + pools[1] + pools[2])
	if barrierHealth == 0 {
		t.Fatal("the barrier never had health")
	}
	// Move Orisa away from the rifle's line so the barrier break is the only possible kill in this burst.
	s.placeFrom(orisa, orisa, [3]float64{5, 0, 0})
	box := s.a.boxes[soldier]
	before := len(box.sent)
	at := barrier.Position
	aim := func(centre [3]float64) input {
		yaw, pitch := aimAt(eyeOf(soldier), centre)
		return input{buttons: btnPrimary, held: true, yaw: wrapYaw(int(math.Round(yaw))), pitch: int(math.Round(pitch))}
	}
	shoot := aim([3]float64{at.X, at.Y + 1.15, at.Z})
	for range 80 {
		if barrier.Died() {
			break
		}
		s.drive(0.1, actor{soldier, steady(shoot)})
	}
	if !barrier.Died() {
		t.Fatal("Soldier's shots did not destroy the barrier")
	}
	const petElimination = 0x0DE0000000001C58
	var barrierDamage uint64
	for _, msg := range box.sent[before:] {
		switch msg.id {
		case messages.HitMessageID:
			hit := jamcodec.MessageAt(msg.value, "+0x78")
			if jamcodec.UintAt(jamcodec.MessageAt(hit, "+0x0"), "+0x0") == uint64(barrier.ID) {
				barrierDamage += jamcodec.UintAt(hit, "+0x4")
				if jamcodec.UintAt(hit, "+0x8")&combat.Killing != 0 {
					t.Error("the barrier's final hit requested a kill marker")
				}
			}
		case messages.PopupMessageID:
			if jamcodec.UintAt(msg.value, "+0x80") == petElimination {
				t.Error("breaking the barrier sent the pet elimination popup")
			}
		case combat.KillNotice:
			t.Error("breaking the barrier sent a player elimination notice")
		}
	}
	if barrierDamage != barrierHealth {
		t.Errorf("Soldier received hit messages for %d of the barrier's %d health", barrierDamage, barrierHealth)
	}

	before = len(box.sent)
	chest := orisa.feet()
	chest[1] += 1.1
	s.drive(0.1, actor{soldier, steady(input{})})
	s.drive(5, actor{soldier, steady(aim(chest))})
	heroMarker, heroNotice := false, false
	for _, msg := range box.sent[before:] {
		switch msg.id {
		case messages.HitMessageID:
			hit := jamcodec.MessageAt(msg.value, "+0x78")
			if jamcodec.UintAt(jamcodec.MessageAt(hit, "+0x0"), "+0x0") == uint64(orisa.body) {
				heroMarker = heroMarker || jamcodec.UintAt(hit, "+0x8")&combat.Killing != 0
			}
		case combat.KillNotice:
			heroNotice = heroNotice || jamcodec.UintAt(jamcodec.MessageAt(msg.value, "+0x84"), "+0x0") == uint64(orisa.body)
		}
	}
	if !heroMarker || !heroNotice {
		t.Errorf("the hero elimination sent kill marker %t and notice %t, want both", heroMarker, heroNotice)
	}
}
