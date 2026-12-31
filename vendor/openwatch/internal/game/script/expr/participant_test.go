// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

type participantCtx struct {
	listVars
	entity uint32
	cfg    expr.Config
}

func (c *participantCtx) Asks() bool             { return true }
func (c *participantCtx) Setting(int) expr.Value { return nil }
func (c *participantCtx) GameMode() uint64       { return 0 }
func (c *participantCtx) Fact(class string, entity uint32, cfg expr.Config) (expr.Value, bool) {
	c.entity, c.cfg = entity, cfg
	return expr.Entity{ID: 9}, class == expr.ParticipantAtClass || class == expr.KilledByClass
}

// Catches: STUConfigVarGetPlayerAtSlot not asking the world with m_team as the entity and m_slot, or not reading unset fields
// as 0.
func TestParticipantAtAsksTheWorldByTeamAndSlot(t *testing.T) {
	c := &participantCtx{listVars: newVars(map[int]expr.Value{5: 1, 6: 3})}
	cfg := expr.Config{"$": expr.ParticipantAtClass, "m_team": dynamic(5, 0), "m_slot": dynamic(6, 0)}
	if got := expr.Evaluate(cfg, c); got != (expr.Entity{ID: 9}) || c.entity != 1 || expr.ToInt(c.cfg["m_slot"], -1) != 3 {
		t.Fatalf("got %v, asked team %d slot %v", got, c.entity, c.cfg["m_slot"])
	}
	expr.Evaluate(expr.Config{"$": expr.ParticipantAtClass}, c)
	if c.entity != 0 || expr.ToInt(c.cfg["m_slot"], -1) != 0 {
		t.Fatalf("unset: asked team %d slot %v, want 0 and 0", c.entity, c.cfg["m_slot"])
	}
}
