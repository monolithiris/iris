// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision_test

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/props"
	"openwatch/internal/testutil"
)

// Catches: a physics prop's material not read from its own model (the Lijiang ball 0x140D, model 0x2F83: its only part's holder
// STURigidBodyShape sets m_densityFactor 0.1, m_impulseFactor 0.65, m_friction 0.3, m_bounce 0.85, m_rollingResistance 0.05 and leaves m_gravityScale at 1).
func TestS27APhysicsPropsMaterialIsItsModelsHolder(t *testing.T) {
	t.Parallel()
	gamePath := filepath.Join(t.TempDir(), "game_path.txt")
	if err := os.WriteFile(gamePath, []byte(gamedatatest.Game(t)), 0o644); err != nil {
		t.Fatal(err)
	}
	library, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), gamePath, gamedatatest.Graphs(t), quiet{})
	if err != nil {
		t.Fatal(err)
	}
	got, ok := library.ObjectMaterial(guidname.EntityBasketball)
	want := props.Material{Density: 0.1, GravityScale: 1, Impulse: 0.65, Friction: 0.3, Restitution: 0.85, Rolling: 0.05, Second: 0.65}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-6 }
	if !ok || !near(got.Density, want.Density) || !near(got.GravityScale, want.GravityScale) || !near(got.Impulse, want.Impulse) ||
		!near(got.Friction, want.Friction) || !near(got.Restitution, want.Restitution) || !near(got.Rolling, want.Rolling) || !near(got.Second, want.Second) {
		t.Fatalf("the ball's material %+v %v, want %+v", got, ok, want)
	}
}
