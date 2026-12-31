// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/world"
)

// goalHeld may only skip the solver where goalDue keeps the held goal and the solver leaves its tick alone.
func TestGoalHeldOnlySkipsWhatTheSolverWouldKeep(t *testing.T) {
	never := func([3]float64) bool { return false }
	for _, ok := range []bool{false, true} {
		for _, seconds := range []float64{0, 0.25, 1} {
			for _, retry := range []float64{0, 0.5, 2} {
				for age := 0; age < 200; age += 3 {
					in := driver.AIIntent{GoalSeconds: seconds, GoalRetrySeconds: retry, GoalRefresh: true}
					held := &madeGoal{ok: ok, tick: 1000}
					tick := 1000 + age
					if !goalHeld(held, in, tick) {
						continue
					}
					touched := seconds > 0 && float64(age)*world.TickSeconds >= seconds
					if goalDue(held, in, tick, never) || touched {
						t.Fatalf("ok %v seconds %v retry %v age %d: held, but the solver would act", ok, seconds, retry, age)
					}
				}
			}
		}
	}
}
