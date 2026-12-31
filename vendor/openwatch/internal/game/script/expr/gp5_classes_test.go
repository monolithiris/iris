// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
)

// tagCtx is a world that knows its entities (or not) and answers the tag index's first entity.
type tagCtx struct {
	*classCtx
	knows        bool
	known        bool
	first        uint32
	asks         int
	any, all, no []uint64
}

func (c *tagCtx) KnowsEntities() bool { return c.knows }
func (c *tagCtx) FirstTagged(anyOf, allOf, noneOf []uint64) (uint32, bool) {
	c.asks++
	c.any, c.all, c.no = anyOf, allOf, noneOf
	return c.first, c.known
}

// Catches: the 1.74 version table naming other classes for roles find_entity_by_tags / var_would_stack_to_top than the
// classes the coverage and the verified rows name (STUConfigVarFindEntity, STUConfigVarWouldVarStackToTop).
func TestTheTagAndStackTopRolesNameTheirClasses(t *testing.T) {
	t.Parallel()
	n := scripttest.Names()
	if n.FindEntity() != expr.EntityOfTagClass || n.WouldStackToTop() != expr.WouldStackToTopClass {
		t.Fatalf("roles name %s / %s", n.FindEntity(), n.WouldStackToTop())
	}
}

// Catches: STUConfigVarFindEntity answering without asking the tag index with its three tag members, or
// answering where the server does not model the client's path: a filter (m_filter, +0x28, vcall +0x150), no tag member
// , a world that does not know its entities, or an index that gives no entity.
func TestClassB3E67A36AsksTheTagIndexWithItsMembers(t *testing.T) {
	t.Parallel()
	anyF, allF, noneF := scripttest.Names().FindEntityFields()
	for hero, cfg := range harvest(t, expr.EntityOfTagClass, 1) {
		if cfg[anyF] == nil && cfg[allF] == nil && cfg[noneF] == nil {
			continue
		}
		c := &tagCtx{classCtx: newClassCtx(), knows: true, known: true, first: 42}
		hasFilter := cfg["m_filter"] != nil // role find_entity_by_tags field filter (+0x28)
		got := expr.Evaluate(cfg, c)
		if hasFilter {
			if got != nil || c.asks != 0 {
				t.Fatalf("%s: a filtered lookup gave %v (asked %d)", hero, got, c.asks)
			}
			continue
		}
		if got != (expr.Entity{ID: 42}) || c.asks != 1 {
			t.Fatalf("%s: %v (asked %d), want entity 42", hero, got, c.asks)
		}
		if len(c.any)+len(c.all)+len(c.no) == 0 {
			t.Fatalf("%s: asked the index with no tags", hero)
		}
		for _, w := range []*tagCtx{{classCtx: newClassCtx(), knows: false, known: true, first: 42},
			{classCtx: newClassCtx(), knows: true, known: false}} {
			if got := expr.Evaluate(cfg, w); got != nil {
				t.Fatalf("%s: knows=%v known=%v gave %v", hero, w.knows, w.known, got)
			}
		}
		cut := expr.Config{"$": cfg["$"]}
		c = &tagCtx{classCtx: newClassCtx(), knows: true, known: true, first: 42}
		if got := expr.Evaluate(cut, c); got != nil || c.asks != 0 {
			t.Fatalf("%s: no tag member gave %v (asked %d)", hero, got, c.asks)
		}
	}
}
