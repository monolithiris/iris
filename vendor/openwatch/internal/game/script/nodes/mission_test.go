// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// Mission task list (STUStatescriptStateAIObjectiveWrapper) and Turret stage (STUStatescriptStateAIDeclarePursuingObjective) run on every real graph that holds them: the state begins
// with its model, a mission list is activated (its child's first sequencer armed, m_subgraphObjectiveActive followed) and released.
func TestMissionTaskListAndTurretStageRunOnRealGraphs(t *testing.T) {
	t.Parallel()
	reg := nodes.New()
	store := scripttest.Graphs(t)
	missions, turrets, children := map[int]bool{}, map[int]bool{}, 0
	for _, index := range store.Indexes() {
		g := store.Graph(index)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil || n.ClientOnly || !n.IsState() || n.State < 0 || (n.Class != stuname.STUStatescriptStateAIObjectiveWrapper && n.Class != stuname.STUStatescriptStateAIDeclarePursuingObjective) {
				continue
			}
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &castWorld{}, Registry: reg, Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
			if err != nil {
				t.Fatalf("graph %d: %v", index, err)
			}
			c.RunFrame(0, nil)
			s := inst.State(n.State)
			s.Begin(0)
			if n.Class == stuname.STUStatescriptStateAIDeclarePursuingObjective {
				if !nodes.IsTurretStage(s) {
					t.Fatalf("graph %d node %d: Turret stage has no model", index, n.Pos)
				}
				turrets[index] = true
				continue
			}
			isMission, active, child := nodes.MissionOf(s, true)
			if !isMission || !active {
				t.Fatalf("graph %d node %d: mission task list model %v, activated %v", index, n.Pos, isMission, active)
			}
			if child {
				children++
			}
			if _, active, _ = nodes.MissionOf(s, false); active {
				t.Fatalf("graph %d node %d: mission task list still active after its release", index, n.Pos)
			}
			missions[index] = true
		}
	}
	// The six mission graphs (0xFF9, 0x100E, 0x1279, 0x196D, 0x196E, 0x19A6) are not held by the data cache (no Collect
	// path reaches them), so only the turret stage's count is a gate; the mission lists run whenever the cache holds them.
	if len(turrets) < 3 {
		t.Fatalf("ran turret stages in %d graphs (want >= 3)", len(turrets))
	}
	t.Logf("mission task list graphs %d (children made %d), turret stage graphs %d", len(missions), children, len(turrets))
}
