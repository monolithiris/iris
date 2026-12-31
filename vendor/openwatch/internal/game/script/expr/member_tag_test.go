// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// memberCtx is a world that knows its entities and gives each entity's variables as entity*1000+id.
type memberCtx struct {
	BaseContext
	first uint32
	asked []uint64
}

func (*memberCtx) KnowsEntities() bool { return true }
func (c *memberCtx) FirstTagged(anyOf, _, _ []uint64) (uint32, bool) {
	c.asked = anyOf
	return c.first, c.first != 0
}
func (*memberCtx) Member(entity uint32, id int) Value { return float64(entity)*1000 + float64(id) }

// Catches: a member of a target tag (06C, 0x0D60...) reading nothing instead of the variable of the entity that carries
// the tag (the tutorial's 0xB59 reads its point's captured flag through the tag 0x2A1; main's collections.go), or one
// read where no entity carries it.
func TestAMemberOfATargetTagReadsTheEntityThatCarriesIt(t *testing.T) {
	const tag = guidname.TagTutorialPoint
	ctx := &memberCtx{first: 7}
	if got := member(Asset{GUID: tag}, 0x2694, ctx); got != float64(7*1000+0x2694) || len(ctx.asked) != 1 || ctx.asked[0] != tag {
		t.Fatalf("got %v (asked %X), want entity 7's #2694", got, ctx.asked)
	}
	ctx.first = 0
	if got := member(Asset{GUID: tag}, 0x2694, ctx); got != nil {
		t.Fatalf("got %v with no entity carrying the tag, want nothing", got)
	}
	if got := member(Asset{GUID: guidname.IdentifierDistortionAmount}, 0x2694, ctx); got != nil {
		t.Fatalf("an identifier asset read %v, want nothing", got)
	}
}
