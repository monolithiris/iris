// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// viewTeamCtx is a world that asks: the local player's view (STUConfigVarGetLocalPlayerPossessedView) is view, and every entity's team is team.
type viewTeamCtx struct {
	*classCtx
	view  expr.Value
	team  int
	asked []uint32
}

func (c *viewTeamCtx) Asks() bool             { return true }
func (c *viewTeamCtx) Setting(int) expr.Value { return nil }
func (c *viewTeamCtx) GameMode() uint64       { return 0 }
func (c *viewTeamCtx) Fact(class string, entity uint32, _ expr.Config) (expr.Value, bool) {
	if class != expr.TeamClass {
		return nil, false
	}
	c.asked = append(c.asked, entity)
	return c.team, true
}
func (c *viewTeamCtx) Native(cfg expr.Config) expr.Value {
	if cfg["$"] == stuname.STUConfigVarGetLocalPlayerPossessedView {
		return c.view
	}
	return c.classCtx.Native(cfg)
}

// Catches: STUConfigVarGetLocalPlayerPossessedViewTeam left to Native, so the map object graphs 0x0FA8,
// 0x0D73 and 0x00F6 logged "not computed on the server" once p110_ownbody's Set Invisible evaluated 0x0FA8 n6's m_firstPersonInvisible.
// : ctx vt+0x40 (the local player) and find the entity as STUConfigVarGetLocalPlayerPossessedView's does, then its team
// , -1 when the world holds no such entity; with no local player (a server's map object or mode) it fails, no value.
func TestClass4E59CD2EIsTheTeamOfTheLocalView(t *testing.T) {
	t.Parallel()
	cfg := expr.Config{"$": stuname.STUConfigVarGetLocalPlayerPossessedViewTeam}
	c, lines := logged()
	if v := expr.Evaluate(cfg, c); v != nil {
		t.Errorf("no local player: %#v; want no value", v)
	}
	if len(*lines) != 0 {
		t.Errorf("no local player logged %q", *lines)
	}
	c2, lines2 := logged()
	ask := &viewTeamCtx{classCtx: c2, view: expr.Entity{ID: 0x80000042}, team: 1}
	if v := expr.Evaluate(cfg, ask); expr.ToInt(v, -9) != 1 {
		t.Errorf("view 0x80000042 of team 1: %#v", v)
	}
	if len(ask.asked) != 1 || ask.asked[0] != 0x80000042 {
		t.Errorf("team asked of %#x; want the view 0x80000042", ask.asked)
	}
	ask.view = nil
	if v := expr.Evaluate(cfg, ask); v != nil {
		t.Errorf("no view entity: %#v; want no value", v)
	}
	if len(*lines2) != 0 {
		t.Errorf("logged %q", *lines2)
	}
}
