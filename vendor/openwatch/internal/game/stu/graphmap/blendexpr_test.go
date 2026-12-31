// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap_test

import (
	"testing"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
)

// Catches (p110_hashsweep): a kind 25 branch condition (STUAnimGameData_Condition_LogicExpression) keeps its expression in m_nodes (hash 9B2111C5, which the
// type table names), and the reader asked for "m_nodes", so every expression came out empty and only leaf 0 decided: a
// condition over two or more leaves (an and/or of categories) held whenever its first leaf held.
func TestBlendSetExpressionConditionsKeepTheirNodes(t *testing.T) {
	t.Parallel()
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	sets, _ := graphmap.NewMapper(reg).BlendSets(gamedatatest.Source(t))
	var multi, withNodes int
	var where []string
	var set string
	var walkCond func(c *animset.Condition)
	walkCond = func(c *animset.Condition) {
		if c == nil {
			return
		}
		if c.Kind == animset.ConditionExpr && len(c.Leaves) > 1 {
			multi++
			where = append(where, set)
			if len(c.Expr) > 0 {
				withNodes++
			}
		}
		for _, l := range c.Leaves {
			walkCond(l)
		}
		for _, o := range c.Of {
			walkCond(o)
		}
	}
	var walkTree func(t *animset.Tree, depth int)
	walkTree = func(t *animset.Tree, depth int) {
		if t == nil || depth > 64 {
			return
		}
		for _, n := range t.Nodes {
			if n.Branch != nil {
				for _, c := range n.Branch.Conditions {
					walkCond(c)
				}
			}
			walkTree(n.Tree, depth+1)
		}
	}
	for key, s := range sets {
		set = key
		for _, t := range s.Items {
			walkTree(t, 0)
		}
	}
	if multi == 0 {
		t.Skip("no expression condition over two or more leaves in the data")
	}
	if withNodes != multi {
		t.Fatalf("%d of %d expression conditions over two or more leaves carry their nodes, want all", withNodes, multi)
	}
	t.Logf("%d expression conditions over two or more leaves, in sets %v", multi, where)
}
