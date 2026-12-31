// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// Winston deploying his Barrier Projector standing (0xFA n26: made 0.1 m over his base position, about 0.6 m over the floor,
// m_restitution 0.5) sees it drop and stay where it lands: once it touches the floor it never rises again (user, played the
// original: no bounce). Catches: s179's first model, which read m_restitution as a floor bounce and threw the
// projector 0.14 m back up.
func TestS179StandingDeployDropsAndStaysWithoutABounce(t *testing.T) {
	t.Parallel()
	s := &Set{cfg: Config{Host: floorHost{}}}
	e := &Entity{Position: expr.Vec3{Y: 0.6}, fallScale: 0.5}
	s.list = []*Entity{e}
	landed := 0
	for f := 1; f <= 120; f++ {
		s.frame = f
		s.fall()
		if landed == 0 && e.Position.Y == 0 {
			landed = f
		}
		if landed != 0 && e.Position.Y != 0 {
			t.Fatalf("frame %d: the projector landed at frame %d is at %.3f again, want it kept on the floor", f, landed, e.Position.Y)
		}
	}
	if landed == 0 || landed == 1 {
		t.Errorf("the projector landed at frame %d, want a drop of some frames from 0.6 m", landed)
	}
	if e.fallScale != 0 {
		t.Error("the projector still falls after landing, want it at rest")
	}
	t.Logf("landed at frame %d", landed)
}
