// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"fmt"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// Catches (census int1103i, 26 lines a run): the spawn wall's graph 0x0FA8 n6 (a Set Invisible) has m_firstPersonInvisible = "the viewer is
// the opponent of the wall's team 0x6F1", the viewer's team read as STUConfigVarGetLocalPlayerPossessedViewTeam; since p110_ownbody evaluates that field on the
// server, the map object's world logged "not computed" and "the server has no answer". fails with no local player
// (ctx vt+0x40): no value, so the field is false on the server and each client evaluates it with its own team.
func TestTheSpawnWallsViewerTeamIsNoValueInAMapObjectsWorld(t *testing.T) {
	t.Parallel()
	graphs := scripttest.Graphs(t)
	g := graphs.Graph(0x0FA8)
	if g == nil {
		t.Skip("no graph 0x0FA8 in the data")
	}
	n6 := g.Node(6)
	if n6 == nil || n6.Fields[stuname.M_firstPersonInvisible] == nil {
		t.Fatal("0x0FA8 n6 has no " + stuname.M_firstPersonInvisible)
	}
	var lines []string
	warn := &expr.Warner{Log: func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }}
	w := &world{r: &Runner{host: nl6HardPointHost{}}}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0x80000025, World: w, Registry: nodes.New(), Graphs: graphs, Warn: warn})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if v := inst.Evaluate(n6.Fields[stuname.M_firstPersonInvisible], nil); expr.Truthy(v) {
		t.Errorf("0x0FA8 n6 "+stuname.M_firstPersonInvisible+" on the server = %#v; want false (no viewer)", v)
	}
	for _, l := range lines {
		t.Errorf("logged %q", l)
	}
}
