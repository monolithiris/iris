// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/guidname"
)

// Catches: a walking body's hit shapes taken from a clip the client does not pose it with. The client's base tree picks the
// direction clip by the sector node STUAnimGameData_NodeStrafe on parameter 0x9, the last input's direction over pi; the
// client's own shapes on a Roadhog walking left and right match clips 0x1349 and 0x134A within 5 mm in the live comparison, and 0x1207 standing (one pose with 0x130A).
func TestRoadhogsBaseTreeTakesTheClipsTheClientShows(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	var body uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Roadhog" {
			body = h.Body
		}
	}
	if body == 0 {
		t.Fatal("no Roadhog")
	}
	set := deps.Graphs.BlendSet(deps.Models.ModelBlendSet(body))
	if set == nil || len(set.Aliases) == 0 {
		t.Fatal("no blend set")
	}
	at := func(throttles [2]int, category uint64) uint64 {
		in := animset.MoveInputs(animset.AimInputs(0), animset.Motion{InputThrottles: throttles, Category: category})
		clip, _ := set.ClipAt(set.Aliases[0], 0, in)
		return clip
	}
	for _, c := range []struct {
		name      string
		throttles [2]int
		category  uint64
		want      uint64
	}{
		{"standing", [2]int{0, 0}, animset.CategoryStanding, guidname.ClipRoadhogStand},
		{"walking right", [2]int{127, 0}, animset.CategoryMoving, guidname.ClipRoadhogWalkRight},
		{"walking left", [2]int{-127, 0}, animset.CategoryMoving, guidname.ClipRoadhogWalkLeft},
	} {
		if got := at(c.throttles, c.category); got != c.want {
			t.Errorf("%s: clip %X, want %X", c.name, got, c.want)
		}
	}
}

// Catches: a standing body's upper body off by up to 11.6 cm from the client's shapes. The client's standing Roadhog is 0x130A with the
// tree's layer 0x120B over it, gated by a branch on the kind 5 condition (a parameter against a threshold) that the server did not
// read; 4 to 9 mm with it in the live comparison. A walking body plays no such layer.
func TestStandingBodyTakesTheTreesIdleLayer(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	want := map[string]uint64{"Roadhog": guidname.ClipRoadhogIdleLayer}
	for _, h := range deps.Heroes.All() {
		set := deps.Models.ModelBlendSet(h.Body)
		in := func(category uint64) animset.Inputs {
			return animset.MoveInputs(animset.AimInputs(0), animset.Motion{Category: category})
		}
		idle, at, _, _ := deps.Models.BaseLayerDelta(set, 0, in(animset.CategoryStanding), 0.5)
		moving, _, _, _ := deps.Models.BaseLayerDelta(set, 0, in(animset.CategoryMoving), 0.5)
		t.Logf("%s set %X: standing %X at %.3f s, moving %X", h.Name, set, idle, at, moving)
		if h.Name == "Sigma" {
			if _, _, weight, _ := deps.Models.BaseLayerDelta(set, 0, in(animset.CategoryStanding), 0.5); math.Abs(float64(weight)-0.6) > 1e-6 {
				t.Errorf("Sigma: standing layer weight %v, want 0.6", weight)
			}
		}
		if w, has := want[h.Name]; has && idle != w {
			t.Errorf("%s: standing layer %X, want %X", h.Name, idle, w)
		}
		if h.Name == "Roadhog" && at <= 0 {
			t.Errorf("%s: no time in the layer", h.Name)
		}
	}
}

// Catches: a standing body posed in a clip the client does not show. Echo's tree branches on a kind 25 expression the server left
// unread (no clip at all); Winston's and Wrecking Ball's stance clips differ by the selector on parameter 0xB7 (2.2 cm and 60 cm). Each
// want is the clip that fits the client's own shapes within 6 mm.
func TestStandingHeroesTakeTheStanceTheClientShows(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	for _, c := range []struct {
		name string
		want uint64
	}{
		{"Echo", guidname.ClipEchoStand},
		{"Winston", guidname.ClipWinstonStand},
		{"Wrecking Ball", guidname.ClipWreckingBallStand},
	} {
		for _, h := range deps.Heroes.All() {
			if h.Name != c.name {
				continue
			}
			in := animset.MoveInputs(animset.AimInputs(0), animset.Motion{Category: animset.CategoryStanding})
			if clip, ok := deps.Models.BaseClipAt(deps.Models.ModelBlendSet(h.Body), 0, in); !ok || clip != c.want {
				t.Errorf("%s: clip %X (%v), want %X", h.Name, clip, ok, c.want)
			}
		}
	}
}
