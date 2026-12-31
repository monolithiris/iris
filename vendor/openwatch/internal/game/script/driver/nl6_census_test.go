// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

type nl6Tags map[uint32]map[uint64]bool

func (d nl6Tags) Tagged(tag uint64) []uint32 {
	var out []uint32
	for _, e := range []uint32{0x80000010, 0x80000011} {
		if d[e][tag] {
			out = append(out, e)
		}
	}
	return out
}

func (d nl6Tags) TagsOf(e uint32) (map[uint64]bool, bool) { t, ok := d[e]; return t, ok }

// Catches (nl6 e2e census): a tag spec read as a value (STUConfigVarFindEntities) in a hero body's graph 0C7A (n10/n160/n162/n300/n309)
// read null: the client's tag spec value answers in any graph, so a body's
// world reads it through the match's directory (BodyWorld.TagIndex).
func TestABodyWorldReadsATagSpecThroughTheMatchDirectory(t *testing.T) {
	t.Parallel()
	w := driver.NewBodyWorld(0, 0, 7, nil)
	inst := fx4Instance(t, w, 7)
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 7101}, true, uint64(0x1000))
	spec := expr.Config{"$": stuname.STUConfigVarFindEntities, stuname.M_acceptTargetTags: expr.Config{"$": "STUConfigVarDynamic", "m_identifier": 7101}}
	if v := w.Native(spec, inst); v != nil {
		t.Fatalf("tag spec without a directory = %v, want null", v)
	}
	w.TagIndex = nl6Tags{0x80000010: {0x1000: true}, 0x80000011: {0x2000: true}}
	got, _ := w.Native(spec, inst).(expr.Array)
	if len(got) != 1 || expr.ToEntity(got[0]) != 0x80000010 {
		t.Errorf("tag spec through the match's directory = %v, want [80000010]", got)
	}
}
