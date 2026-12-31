// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"math"
	"strings"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// Catches: a Detect contact (STUStatescriptStateTargetEffect) of a real hero graph whose fields the server cannot read (no direction, no length)
// so it casts nothing, or a contact-list node (no direction) that casts.
func TestDetectContactCastsOnRealHeroGraphs(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	heroes, lists := map[string]bool{}, map[string]bool{}
	for _, guid := range store.BodyGUIDs() {
		body := store.Bodies()[guid]
		indexes := append([]int(nil), body.Weapons...)
		for _, bg := range body.Graphs {
			indexes = append(indexes, bg.Graph)
		}
		for _, index := range indexes {
			g := store.Graph(index)
			if g == nil {
				continue
			}
			for _, n := range g.Nodes {
				if n.Class != stuname.STUStatescriptStateTargetEffect || n.State < 0 {
					continue
				}
				w := &yawCastWorld{castWorld{answer: nodes.RayResult{Ran: true, Hit: true}}}
				c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: w, Registry: nodes.New(), Graphs: store})
				inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
				if err != nil {
					t.Fatalf("%s graph %d: %v", body.Name, index, err)
				}
				c.RunFrame(0, nil)
				inst.State(n.State).Begin(0)
				if n.Fields[stuname.M_environmentRaycastDirWS] == nil { // a contact-list node (m_affectedEntities only, graph 67 on every hero): no line
					if len(w.rays) != 0 {
						t.Errorf("%s graph %d node %d: a list-only node cast %+v", body.Name, index, n.Pos, w.rays[0])
					}
					lists[strings.ToLower(body.Name)] = true
					continue
				}
				if len(w.rays) == 0 {
					continue // its direction is a variable the graph has not written yet // its m_affectedEntities holds an entity, or the direction is a variable not written yet
				}
				q := w.rays[0]
				length := math.Sqrt(math.Pow(q.End.X-q.Origin.X, 2) + math.Pow(q.End.Y-q.Origin.Y, 2) + math.Pow(q.End.Z-q.Origin.Z, 2))
				if length <= 0 || math.IsNaN(length) {
					t.Errorf("%s graph %d node %d: line %+v -> %+v", body.Name, index, n.Pos, q.Origin, q.End)
				}
				heroes[strings.ToLower(body.Name)] = true
			}
		}
	}
	t.Logf("heroes whose Detect contact cast: %v; heroes with contact-list nodes: %d", heroes, len(lists))
	if len(heroes) < 1 || len(lists) < 3 {
		t.Errorf("Detect contact cast on %d heroes' graphs (want >= 1), list nodes on %d (want >= 3)", len(heroes), len(lists))
	}
}

// Catches: the server turning a point of the owner's frame by another yaw convention than the client's look (yaw 0 looks
// along +z, forward (sin yaw, 0, cos yaw), right (-cos yaw, 0, sin yaw); input_map.rs Look).
func TestTheOwnersFrameFollowsTheClientsYawConvention(t *testing.T) {
	t.Parallel()
	for _, yaw := range []float64{0, 0.5, math.Pi / 2, -2.0, math.Pi} {
		sin, cos := math.Sin(yaw), math.Cos(yaw)
		forward := nodes.ModelToWorld(expr.Vec3{}, sin, cos, expr.Vec3{Z: 1})
		if math.Abs(forward.X-sin) > 1e-9 || math.Abs(forward.Y) > 1e-9 || math.Abs(forward.Z-cos) > 1e-9 {
			t.Errorf("yaw %v: model +z -> %+v, the client's forward (%v, 0, %v)", yaw, forward, sin, cos)
		}
		right := nodes.ModelToWorld(expr.Vec3{}, sin, cos, expr.Vec3{X: -1})
		if math.Abs(right.X+cos) > 1e-9 || math.Abs(right.Z-sin) > 1e-9 {
			t.Errorf("yaw %v: model -x -> %+v, the client's right (%v, 0, %v)", yaw, right, -cos, sin)
		}
	}
}
