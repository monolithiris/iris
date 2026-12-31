// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/projectiles"
)

// Catches: a projectile whose volley leaves an entity landing with nothing made, the Biotic Field made twice (its projectiles
// open it), or every projectile of a volley leaving one.
func TestALandedProjectileLeavesItsVolleysEntity(t *testing.T) {
	t.Parallel()
	type made struct {
		maker   uint32
		landing projectiles.Landing
		at      Vec
	}
	var got []made
	c := &Combat{cfg: Config{Landing: func(maker uint32, l projectiles.Landing, at, _, _ Vec, _ uint32) {
		got = append(got, made{maker, l, at})
	}}}
	mine := projectiles.Landing{Definition: guidname.EntityVenomMine, Script: 0x57}
	c.landed(&Rocket{Body: 7, Position: Vec{1, 2, 3}, Leaves: mine})
	c.landed(&Rocket{Body: 7, Position: Vec{1, 2, 3}, Leaves: mine, Index: 1, Count: 2})
	c.landed(&Rocket{Body: 7, Leaves: projectiles.Landing{Definition: guidname.EntityField}})
	c.landed(&Rocket{Body: 7})
	if len(got) != 1 || got[0] != (made{7, mine, Vec{1, 2, 3}}) {
		t.Fatalf("the landings made %+v, want the mine once at (1, 2, 3)", got)
	}
}
