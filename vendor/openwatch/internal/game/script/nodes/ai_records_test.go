// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// askedAIWorld is a world with an AI that keeps the classes its graphs ask it (Native).
type askedAIWorld struct {
	aiWorld
	asked []string
}

func (w *askedAIWorld) Native(cfg expr.Config, inst *runtime.Instance) expr.Value {
	class, _ := cfg["$"].(string)
	w.asked = append(w.asked, class)
	return w.aiWorld.Native(cfg, inst)
}

// The request fields of the four AI states that hold a data record (role types STURadialSamplerParameters, STUGoalFitShape,
// STUAISpatialRegistryShape, STUAnimCurve: classes that do not derive from STUConfigVar) are not config vars: the engine reads
// the record's own fields (a distance envelope's radial sampling, ReadIn of a reservation's m_shape), and no world is asked of
// the record's class. The census heard them as unanswered config vars (Uprising's 0x0DFB n6, 0x0D8F n49 and n77, Storm
// Rising's 0x11E3 n43); the record's config vars are still evaluated where they are read.
func TestAnAIStatesDataRecordIsNoQuestionForItsWorld(t *testing.T) {
	t.Parallel()
	radial := `{"$": "STURadialSamplerParameters", "m_maxRadius": ` + floatVar(3) + `, "m_approxArcLengthPerSample": ` + floatVar(0.5) +
		`, "m_numRings": {"$": "STUConfigVarInt", "m_value": 2}, "m_sampleCenter": {"$": "STUConfigVarBool", "m_value": 1}}`
	sphere := func(class string) string {
		return `{"$": "` + class + `", "m_radius": ` + floatVar(1.5) + `, "m_position": {"$": "STUConfigVarVec3", "m_value": {"x": 1, "y": 2, "z": 3}}}`
	}
	for _, c := range []struct{ class, field, record, recordClass string }{
		{"STUStatescriptStatePathGoal_DistanceEnvelope", "m_optionalRadialSampling", radial, "STURadialSamplerParameters"},
		{"STUStatescriptStatePathGoal_SpatialRegistry", "m_optionalFitShape", sphere("STUGoalFitShape_Sphere"), "STUGoalFitShape_Sphere"},
		{"STUStatescriptStateSpatialRegistryReservation", "m_shape", sphere("STUAISpatialRegistryShape_Sphere"), "STUAISpatialRegistryShape_Sphere"},
		{"STUStatescriptStateAIDPSFalloffCurve", "m_animCurve", `{"$": "STUAnimCurve", "m_compiled": {"$": "STUAnimCurveCompiled", "m_timeKeys": [-0.0023310024, 0.5023391, 0.99766356], "m_valueKeys": [1, 0.75, 0.25]}}`, "STUAnimCurve"},
	} {
		w := &askedAIWorld{}
		_, inst := rigOn(t, w, []int{0}, node(0, 0, c.class, `, "`+c.field+`": `+c.record))
		inst.State(0).Begin(0)
		if len(w.told) != 1 {
			t.Fatalf("%s: the AI was told %d states", c.class, len(w.told))
		}
		for _, asked := range w.asked {
			if asked == c.recordClass {
				t.Errorf("%s: its %s (%s) was asked of the world", c.class, c.field, asked)
			}
		}
		if c.class == "STUStatescriptStatePathGoal_DistanceEnvelope" {
			f := w.told[0].Fields
			if expr.Float(f[nodes.EnvelopeRadialMax]) != 3 || expr.Float(f[nodes.EnvelopeRadialArc]) != 0.5 || expr.Float(f[nodes.EnvelopeRadialRings]) != 2 {
				t.Errorf("the envelope's radial sampling: %v", f)
			}
		}
		if c.class == "STUStatescriptStateAIDPSFalloffCurve" {
			// Storm Rising 0x11E3 n43 (uid 74) supplies these compiled keys.
			times, _ := w.told[0].Fields["m_timeKeys"].(expr.Array)
			values, _ := w.told[0].Fields["m_valueKeys"].(expr.Array)
			if len(times) != 3 || len(values) != 3 || expr.Float(times[1]) != 0.5023391 || expr.Float(values[1]) != 0.75 {
				t.Fatalf("the falloff curve keys: times %v, values %v", times, values)
			}
		}
		if c.class == "STUStatescriptStateSpatialRegistryReservation" {
			if at, ok := w.told[0].ReadIn(c.field, "m_position").(expr.Vec3); !ok || at != (expr.Vec3{X: 1, Y: 2, Z: 3}) {
				t.Errorf("the reservation's place %v", at)
			}
		}
	}
}
