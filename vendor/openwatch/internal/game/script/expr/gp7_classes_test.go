// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"strconv"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// countCtx is a context that counts one entity's entities of each definition.
type countCtx struct {
	*classCtx
	counts map[uint32]map[uint64]int
	asked  [][2]uint64
}

// The asked classes: GetOwner's controller (m_petMaster is STUConfigVarGetPrimaryPossessorEntity over GetOwner) is the owner's player entity 0x3F.
func (c *countCtx) Asks() bool             { return true }
func (c *countCtx) Setting(int) expr.Value { return nil }
func (c *countCtx) GameMode() uint64       { return 0 }
func (c *countCtx) Fact(class string, _ uint32, _ expr.Config) (expr.Value, bool) {
	if class == stuname.STUConfigVarGetPrimaryPossessorEntity {
		return expr.Entity{ID: 0x3F}, true
	}
	return nil, false
}

func (c *countCtx) OwnedOfDefinition(entity uint32, def uint64) (int, bool) {
	c.asked = append(c.asked, [2]uint64{uint64(entity), def})
	of, ok := c.counts[entity]
	if !ok {
		return 0, false
	}
	return of[def], true
}

// Catches: STUConfigVarGetNumPets answering Native on a host that counts, not asking the host
// with m_petMaster's entity and m_petEntityType's definition, or answering anything but 0 for an entity the host does not know
// . Symmetra's HUD #1674 reads it (0x157E n17).
func TestClass967463ABCountsTheEntitysEntitiesOfTheDefinition(t *testing.T) {
	t.Parallel()
	cfgs := instancesOf(t, expr.OwnedOfDefinitionClass)
	if len(cfgs) == 0 {
		t.Skip("no " + stuname.STUConfigVarGetNumPets + " instance")
	}
	seen := 0
	for _, cfg := range cfgs {
		probe := &countCtx{classCtx: newClassCtx()}
		probe.owner = expr.Entity{ID: 0x41}
		got := expr.Evaluate(cfg, probe)
		if len(probe.asked) == 0 {
			continue // the entity or the definition gives nothing in this context: no value, as stock
		}
		if got != 0 {
			t.Fatalf("%v: unknown entity: %#v, want 0", cfg, got)
		}
		seen++
		entity, def := uint32(probe.asked[0][0]), probe.asked[0][1]
		if def != guidname.EntitySentryTurret && def>>48 != 0x0400 {
			t.Fatalf("asked definition %#x, want an 003 entity definition", def)
		}
		host := &countCtx{classCtx: newClassCtx(), counts: map[uint32]map[uint64]int{entity: {def: 2}}}
		host.owner = expr.Entity{ID: 0x41}
		if got := expr.Evaluate(cfg, host); got != 2 {
			t.Fatalf("%v: %#v, want the host's count 2", cfg, got)
		}
	}
	if seen == 0 {
		t.Fatalf("no instance asked the host (%d instances; first %v)", len(cfgs), cfgs[0])
	}
}

// Catches: STUConfigVarReticleNumericSetting giving another value than the client's default record for its
// kind m_setting (the server keeps no player settings record, the table +0x140, so the default record that
// returns is the answer: client-constants natives.reticle_setting.<kind>).
func TestClassC76C63AFIsTheClientsDefaultReticleSetting(t *testing.T) {
	t.Parallel()
	cfgs := instancesOf(t, stuname.STUConfigVarReticleNumericSetting)
	if len(cfgs) == 0 {
		t.Skip("no " + stuname.STUConfigVarReticleNumericSetting + " instance")
	}
	consts := clientconst.Default()
	for _, cfg := range cfgs {
		kind := data.Int(cfg[stuname.M_setting])
		e, ok := consts.Entry("natives.reticle_setting." + strconv.Itoa(kind))
		if !ok {
			t.Fatalf("kind %d: no client constant", kind)
		}
		got := expr.Evaluate(cfg, newClassCtx())
		if got == nil || expr.Float(got) != expr.F32(e.Number()) && expr.Float(got) != e.Number() {
			t.Fatalf("kind %d: %#v, want %v", kind, got, e.Number())
		}
	}
}
