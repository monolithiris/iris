// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

import (
	"reflect"
	"testing"
)

// Catches: steps between Keep and Put that leave a trace on the body (the mover's fall look-ahead, which the client never
// steps): its rounds, contacts and their caches. A body kept, moved elsewhere and put back is one that never moved.
func TestABodyPutBackGoesOnAsOneThatNeverMoved(t *testing.T) {
	world := NewStaticWorld([]*StaticShape{NewStaticShape(wallZ(3), nil, 0)})
	other := []Obstacle{{A: V3{1.2, 1, -5}, B: V3{1.2, 1, 10}, Radius: 0.5, Mask: 0xFFFF, Entity: 7}}
	kept, still := NewCharacterBody(0.5, 1.5, world, 1), NewCharacterBody(0.5, 1.5, world, 1)
	tick := func(b *CharacterBody, list []Obstacle, d V3) MoveResult {
		b.SetObstacles(list)
		return b.Move(d, float64(float32(0.016)), b.Budget, true)
	}
	for _, b := range []*CharacterBody{kept, still} {
		b.Teleport(V3{0, 0, 0})
		for range 30 {
			tick(b, other, V3{0, 0, 0.1})
		}
	}
	k := kept.Keep()
	elsewhere := []Obstacle{{A: V3{-1, 1, 2}, B: V3{-1, 2, 2}, Radius: 0.4, Mask: 0xFFFF, Entity: 9}}
	for range 12 {
		tick(kept, elsewhere, V3{-0.2, 0, 0.3})
	}
	kept.Put(k)
	if !reflect.DeepEqual(kept, still) {
		t.Fatalf("the body put back is not the one that never moved:\n%+v\n%+v", *kept, *still)
	}
	for n := range 10 {
		if a, b := tick(kept, other, V3{0.05, 0, 0.1}), tick(still, other, V3{0.05, 0, 0.1}); !reflect.DeepEqual(a, b) {
			t.Fatalf("tick %d after the put: %+v, one that never moved %+v", n, a, b)
		}
	}
}
