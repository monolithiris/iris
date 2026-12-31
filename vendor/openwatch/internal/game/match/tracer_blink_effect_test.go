// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/world"
)

func TestObserverGetsTracerBlinkMovementFramesAfterLoss(t *testing.T) {
	t.Parallel()
	game := practice([2]int{1, 1})
	s := newSceneTuned(t, game.TeamSizes, func(d *Deps) { d.Collision = floorLibrary(t, game) },
		sceneHero{"Tracer", guidname.HeroTracer, 0}, sceneHero{"Observer", tankHero, 1})
	tracer, observer := s.order[0], s.order[1]
	s.placeFrom(tracer, tracer, [3]float64{0, 0, 30})
	s.placeFrom(observer, tracer, [3]float64{2, 0, 12})
	sent, received := viewOf(t, s.a, observer), viewOf(t, s.a, observer)
	lost := 0
	pull := received.Pull
	received.Pull = func() []clientview.Sent {
		return slices.DeleteFunc(pull(), func(s clientview.Sent) bool {
			return lost != 0 && s.Update.Entity == tracer.body && s.Update.ChunkLast == lost
		})
	}
	const blinkGraph = 0x24
	g := s.a.m.deps.Graphs.Graph(blinkGraph)
	state := g.Node(9).State
	s.a.ackDelay(tracer, 2, nil)
	s.a.ackDelay(observer, pingTrip, func(u *world.EntityUpdate) bool {
		if lost != 0 || u.Entity != tracer.body || u.Chunk == nil {
			return false
		}
		for _, applied := range sent.Entity(tracer.body).Applied {
			if applied.Frame.Last != u.ChunkLast {
				continue
			}
			for _, instance := range applied.Frame.Instances {
				if instance.Graph == blinkGraph {
					if value, _ := instance.States[state].Payload["value"].(int); value > 0 {
						lost = u.ChunkLast
						return true
					}
				}
			}
			break
		}
		return false
	})
	idle := actor{observer, steady(input{})}
	s.drive(1, actor{tracer, steady(input{})}, idle)
	if !s.a.m.combat.Observers().Has(observer, tracer.body) {
		t.Fatal("observer did not get Tracer's body")
	}
	var want []int
	for _, yaw := range []int{0, 16384, 32768} {
		want = append(want, int(tracer.lastCommand.Frame)+1)
		s.drive(0.256, actor{tracer, steady(input{buttons: btnShift, yaw: yaw})}, idle)
	}
	s.drive(0.7, actor{tracer, steady(input{})}, idle)
	if lost == 0 {
		t.Fatal("no Blink chunk was lost")
	}

	var got []int
	for _, applied := range received.Entity(tracer.body).Applied {
		if applied.Frame.Owner || applied.Frame.Refused {
			continue
		}
		for _, instance := range applied.Frame.Instances {
			if instance.Graph != blinkGraph {
				continue
			}
			stamp, _ := instance.States[state].Payload["value"].(int)
			if stamp > 0 && !slices.Contains(got, stamp) {
				got = append(got, stamp)
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("observer got Blink stamps %v, want movement frames %v", got, want)
	}
}
