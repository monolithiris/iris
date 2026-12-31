// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

import "testing"

// Catches: another character's contact made again at the head of the list at every SetObstacles. The client's broadphase keeps a
// pair while the proxies meet, so a wall met
// later lies before it and the move solves the wall first; the server had solved the
// character first on every tick (glorp's Practice Range corner: Doomfist 6-7 mm inside a training bot).
func TestACharactersContactKeepsItsPlaceBehindAWallMetLater(t *testing.T) {
	body := NewCharacterBody(0.5, 1.5, NewStaticWorld([]*StaticShape{NewStaticShape(wallZ(3), nil, 0)}), 1)
	body.Teleport(V3{0, 0, 0})
	other := Obstacle{A: V3{1.2, 1, -5}, B: V3{1.2, 1, 10}, Radius: 0.5, Mask: 0xFFFF, Entity: 7}
	var first contact
	order := func() (wall, character int) {
		wall, character = -1, -1
		for i, c := range body.contacts {
			if c.shape().Dynamic {
				character = i
				if first == nil {
					first = c
				}
			} else {
				wall = i
			}
		}
		return wall, character
	}
	for tick := 0; tick < 30; tick++ {
		body.SetObstacles([]Obstacle{other})
		body.Move(V3{0, 0, 0.1}, float64(float32(0.016)), 20, true)
		order()
	}
	wall, character := order()
	if wall < 0 || character < 0 {
		t.Fatalf("contacts: wall %d character %d, want both", wall, character)
	}
	if wall > character {
		t.Errorf("the wall's contact is at %d, the character's at %d: the character's was made again at the head", wall, character)
	}
	body.SetObstacles([]Obstacle{other})
	body.Move(V3{}, float64(float32(0.016)), 20, true)
	if _, c := order(); c < 0 || body.contacts[c] != first {
		t.Errorf("the character's contact was made again")
	}
}
