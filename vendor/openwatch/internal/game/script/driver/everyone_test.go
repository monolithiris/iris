// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// The notice targets (STUConfigVarSeenByEntitiesList, graph 0x0020 n15 m_targets: the "everyone but self" a body's game message goes to) are
// built on the "everyone" class (STUStatescriptGameMessageTargetBroadcast): a body world that knows the match's listeners answers both, the notice
// targets without the named entity. Without Listeners both stay null ("the server has no answer", 649 bodies in the
// 2026-10-28 logs) and the message reaches no one.
//
// Catches: a hero's notice to the other entities (a voice line, an "enemy ultimate" cue) is sent to no one.
// Oracle:.
func TestNoticeTargetsAreTheListenersButTheSubject(t *testing.T) {
	f := loadFixture(t)
	const other, bot = 0xA0000202, 0xC0001000
	for _, hero := range []uint64{guidname.HeroSoldier76, guidname.HeroReaper, guidname.HeroTracer} {
		listeners := []uint32{entityID, other, bot}
		b := f.body(t, hero, entityID, start, func(cfg *driver.Config) {
			cfg.Wire = func(b *driver.BodyScript) { b.World.Listeners = func() []uint32 { return listeners } }
		})
		inst := b.Comp.Instances()[0]
		node := f.store.Graph(0x0020).Node(15)
		cfg, ok := node.Field("m_targets").(data.Object)
		if !ok || cfg["$"] != stuname.STUConfigVarSeenByEntitiesList {
			t.Fatalf("graph 0020 n15 m_targets is %v, want "+stuname.STUConfigVarSeenByEntitiesList, node.Field("m_targets"))
		}
		got, _ := inst.Evaluate(cfg, nil).(expr.Array)
		var ids []uint32
		for _, e := range got {
			ids = append(ids, expr.ToEntity(e))
		}
		subject := expr.ToEntity(inst.Evaluate(cfg[stuname.M_observedEntity], nil))
		want := slices.DeleteFunc(slices.Clone(listeners), func(e uint32) bool { return e == subject })
		if !slices.Equal(ids, want) {
			t.Errorf("hero %X: notice targets %X (subject %X), want %X", hero, ids, subject, want)
		}
		if all := b.World.Native(expr.Config{"$": stuname.STUStatescriptGameMessageTargetBroadcast}, inst); len(all.(expr.Array)) != 3 {
			t.Errorf("hero %X: everyone = %v, want the 3 listeners", hero, all)
		}
		if none := b.World.Native(expr.Config{"$": stuname.STUStatescriptGameMessageTargetBroadcast, stuname.M_toGameAdmin: 0}, inst); len(none.(expr.Array)) != 0 {
			t.Errorf("hero %X: everyone without "+stuname.M_toGameAdmin+" = %v, want none (no kind-1 record)", hero, none)
		}
	}
}
