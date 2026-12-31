// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// stickWorld answers the stick state with the entity it is given (known) and keeps the sphere it was asked about.
type stickWorld struct {
	runtime.BaseWorld
	stuck  uint32
	known  bool
	asked  expr.Vec3
	radius float64
}

func (w *stickWorld) StickTo(_ uint32, offset expr.Vec3, radius float64) (uint32, bool) {
	w.asked, w.radius = offset, radius
	return w.stuck, w.known
}

// The stick state STUStatescriptStateSphereInterference, which the client leaves to the server (its parent's generic state), asks the world what the sphere
// of m_radius at m_offset touches, writes the entity to m_out_InterferingEntity and follows m_onInterference; a world that cannot tell leaves it
// plain.
func TestTheStickStateWritesWhatItsSphereTouches(t *testing.T) {
	t.Parallel()
	stick := stateNode(0, stuname.STUStatescriptStateSphereInterference, `, "m_offset": {"$": "STUConfigVarVec3", "m_value": {"$": "teVec3", "X": 0, "Y": 0.19, "Z": 0}}`+
		`, "m_radius": `+floatVar(0.19)+`, "m_out_InterferingEntity": `+dynamicVar(6864)+`, "m_onInterference": `+outPlugTo(1))
	for _, known := range []bool{true, false} {
		w := &stickWorld{stuck: bystander, known: known}
		_, inst := rigOn(t, w, []int{0}, stick, setVarThen(1, 9, 1, -1))
		inst.State(0).Begin(0)
		written := expr.ToEntity(varOf(inst, 6864)) == bystander
		if w.radius != float64(float32(0.19)) || written != known || varIs(inst, 9, 1) != known {
			t.Fatalf("known %v: asked radius %v at %v, wrote the entity %v, followed the plug %v", known, w.radius, w.asked,
				written, varIs(inst, 9, 1))
		}
	}
}
