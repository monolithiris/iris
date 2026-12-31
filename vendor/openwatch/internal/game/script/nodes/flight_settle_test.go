// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"fmt"
	"testing"

	"openwatch/internal/game/script/expr"
)

// flyWorld is a castWorld that moves its entity on a flight and keeps whether each step asked for the settle.
type flyWorld struct {
	castWorld
	settles []bool
}

func (w *flyWorld) Teleport(uint32, expr.Vec3) bool { return true }
func (w *flyWorld) Stands(uint32) (expr.Vec3, bool) { return expr.Vec3{Y: 1}, true }
func (w *flyWorld) Fly(_ uint32, _ expr.Vec3, settle bool) bool {
	w.settles = append(w.settles, settle)
	return true
}

// Catches: a ScriptedFlight with no m_hoverHeight that loses the teleport's settle on the ground (the F-2410 hover rule taken
// for every flight), or a hovering one (Sigma's barrier, 0x1A2A n22) that still takes it.
func TestAFlightSettlesOnlyWithoutAHoverHeight(t *testing.T) {
	t.Parallel()
	hover := fmt.Sprintf(`, "m_hoverHeight": %s, "m_hoverRaycastType": {"$": "STUConfigVarRayCastType", "m_rayCastType": "0x06900000000000A1"}`,
		floatVar(1.75))
	for _, c := range []struct {
		name, extra string
		settle      bool
	}{
		{"no hover height", "", true},
		{"a hover height", hover, false},
	} {
		w := &flyWorld{}
		fields := fmt.Sprintf(`, "m_direction": %s, "m_speed": %s%s`, vec3Cfg(1, 0, 0), floatVar(10), c.extra)
		comp, inst := castRig(t, w, node(0, 0, "STUStatescriptStateScriptedFlight", fields))
		comp.RunFrame(0, nil)
		inst.State(0).Begin(0)
		comp.RunFrame(1, nil)
		if len(w.settles) == 0 {
			t.Fatalf("%s: the flight took no step", c.name)
		}
		for _, settle := range w.settles {
			if settle != c.settle {
				t.Errorf("%s: a step asked settle %v, want %v", c.name, settle, c.settle)
			}
		}
	}
}
