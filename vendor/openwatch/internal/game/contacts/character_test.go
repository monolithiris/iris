// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

import "testing"

// Of the shapes SetObstacles puts in, only the other characters' capsules are characters (the plane's byte +29, which the
// roll's contact step reads): a map object's shape is Dynamic and no character.
func TestOnlyAnotherCharactersCapsuleIsACharacter(t *testing.T) {
	t.Parallel()
	b := NewCharacterBody(0.5, 1.5, NewStaticWorld(nil), 1)
	object := NewObstacleShape(&Capsule{A: V3{5, 0, 0}, B: V3{5, 1, 0}, Radius: 0.5}, nil, 7)
	b.SetObstacles([]Obstacle{{A: V3{2, 0.5, 0}, B: V3{2, 1.5, 0}, Radius: 0.5, Mask: 1}, {Shape: object}})
	shapes := b.Obstacles()
	if len(shapes) != 2 || !shapes[0].Character || !shapes[0].Dynamic || shapes[1].Character || !shapes[1].Dynamic {
		t.Fatalf("the obstacles' kinds: %+v", shapes)
	}
}
