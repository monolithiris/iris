// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"runtime"
	"testing"
	"unsafe"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/world"
)

func TestStandingTurnRetainsOnlyPlacement(t *testing.T) {
	const entity = 0xC0001234
	m := Match{tick: 10}
	viewer := &Player{slot: 3}
	turn := m.standingTurn(viewer)
	if !turn.due(entity) || !turn.moved(entity, world.Movement{}) {
		t.Fatal("an unseen entity needs its first record")
	}
	record := world.Movement{
		Position: [3]float64{1.25, 2.5, 3.75}, Yaw: 40000, Tilt: -40000, Roll: 17,
		Parent: &world.Parent{Entity: 24, Key: 6},
		Pose:   world.AimPose{Present: true, Alias: 3, Phase: 0.5},
	}
	turn.sending(entity, record)
	size, full := unsafe.Sizeof(turn.sent[entity]), unsafe.Sizeof(record)
	if size >= full {
		t.Errorf("retained value uses %d bytes, want less than the full %d-byte movement", size, full)
	}
	t.Logf("retained value %d bytes, full movement %d bytes", size, full)
	for _, tc := range []struct {
		name   string
		edit   func(*world.Movement)
		change bool
	}{
		{"position", func(r *world.Movement) { r.Position[0]++ }, true},
		{"turn", func(r *world.Movement) { r.Yaw += 65536 }, true},
		{"tilt", func(r *world.Movement) { r.Tilt++ }, true},
		{"roll", func(r *world.Movement) { r.Roll++ }, true},
		{"aim count", func(r *world.Movement) { r.Aim.Count++ }, true},
		{"unused aim slot", func(r *world.Movement) { r.Aim.Points[3][0]++ }, true},
		{"pose phase", func(r *world.Movement) { r.Pose.Phase = 1 }, true},
		{"pose removed", func(r *world.Movement) { r.Pose.Present = false }, true},
		{"other wire fields", func(r *world.Movement) {
			r.Pitch, r.Break, r.Parent = 6, 8, nil
			r.Velocity[2]++
			r.Biped.Present = true
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := record
			tc.edit(&next)
			if got := turn.moved(entity, next); got != tc.change {
				t.Errorf("moved = %v, want %v", got, tc.change)
			}
		})
	}
	// An id used again keeps its last sent placement and its old settling tick.
	m.tick = 3*objectSettleTicks + entity%objectSettleTicks
	m.standingTurn(viewer)
	m.tick++
	turn = m.standingTurn(viewer)
	if turn.due(entity) || turn.moved(entity, record) {
		t.Fatal("a reused id with the same placement got a new settle period")
	}
	e := &entities.Entity{ID: entity}
	for _, p := range []*world.Parent{record.Parent, nil, {Key: 6}} {
		record.Parent = p
		turn.sending(entity, record)
		last := m.madePlaceOf(viewer, turn, e)
		var heldBy uint32
		if p != nil {
			heldBy = p.Entity
		}
		if !last.Sent || last.Drawn != record.Position || last.HeldBy != heldBy {
			t.Errorf("last sent %v at %v held by %d, want true at %v held by %d",
				last.Sent, last.Drawn, last.HeldBy, record.Position, heldBy)
		}
	}
}

func BenchmarkStandingTurnRetention(b *testing.B) {
	const viewers, entriesPerViewer = 12, 4800
	record := world.Movement{Position: [3]float64{1, 2, 3}, Aim: world.NewAimPoints([][3]float64{{0, 0, 1}}),
		Pose: world.AimPose{Present: true, Alias: 20, Phase: 0.5}, Parent: &world.Parent{Entity: 10, Key: 14}}
	b.Run("movement", func(b *testing.B) {
		for b.Loop() {
			var byViewer [viewers]map[uint32]world.Movement
			for i := range byViewer {
				sent := make(map[uint32]world.Movement)
				for id := range uint32(entriesPerViewer) {
					sent[id] = record
				}
				byViewer[i] = sent
			}
			runtime.KeepAlive(byViewer)
		}
	})
	b.Run("placement", func(b *testing.B) {
		for b.Loop() {
			var byViewer [viewers]standingTurn
			for i := range byViewer {
				turn := standingTurn{sent: make(map[uint32]sentPlacement)}
				for id := range uint32(entriesPerViewer) {
					turn.sending(id, record)
				}
				byViewer[i] = turn
			}
			runtime.KeepAlive(byViewer)
		}
	})
}
