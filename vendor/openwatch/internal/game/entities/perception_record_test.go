// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// healthHost answers a target's share of its health, as the match's host does (PainHost.HealthShare); a target it does not
// list has no health.
type healthHost map[uint32]float64

func (h healthHost) Kind(uint32) (bool, bool) { return true, false }

func (h healthHost) HealthShare(entity uint32) (float64, bool) {
	share, ok := h[entity]
	return share, ok
}

// Catches: a perceived target's record holding no health (the 's writer fills +0x304 each pass:
// clamp(health / most, 0, 1), and 0 for a target with no health component), so the health selector had nothing of the
// record to read.
func TestAPerceivedTargetsRecordHoldsItsHealthFraction(t *testing.T) {
	t.Parallel()
	host := healthHost{2: 0.4, 3: 1.25}
	engine := &driver.AIEngine{}
	engine.Perceive(1, expr.Vec3{}, []driver.Perceived{
		Perceived(2, expr.Vec3{X: 5}, false, true, host),
		Perceived(3, expr.Vec3{X: 6}, false, true, host),
		Perceived(4, expr.Vec3{X: 7}, false, true, host),
	})
	records, _ := engine.Records()
	want := map[uint32]float64{2: 0.4, 3: 1, 4: 0}
	if len(records) != len(want) {
		t.Fatalf("%d records, want %d", len(records), len(want))
	}
	for _, r := range records {
		if r.Health != want[r.Entity] {
			t.Errorf("entity %d: health %v, want %v", r.Entity, r.Health, want[r.Entity])
		}
	}
	host[2] = 0.1
	engine.Perceive(2, expr.Vec3{}, []driver.Perceived{Perceived(2, expr.Vec3{X: 5}, false, false, host)})
	if r, ok := engine.Record(2); !ok || r.Health != 0.1 {
		t.Errorf("an unseen target's record: health %v (held %v), want 0.1: the writer refreshes it each pass", r.Health, ok)
	}
}

// Catches: the health selector rating a candidate by the host's live share, or not at all without one, instead of by its
// record's +0x304, which the 's selector score reads. 0x0BE8 n60: 0 at full health, 1 at 0.2.
func TestTheHealthSelectorRatesTheRecordsHealth(t *testing.T) {
	t.Parallel()
	fields := map[string]expr.Value{"m_percentageForMinScore": 1.0, "m_percentageForMaxScore": 0.2, "m_minScore": 0.0, "m_maxScore": 1.0}
	s := TargetSelection{[]nodes.AIState{{Class: selectHealth, Read: func(field string, _ int, _ expr.Value) expr.Value { return fields[field] }}}}
	records := []expr.AITargetRecord{{Entity: 2, Visible: true, Health: 0.6}}
	cands := Candidates(records, nil, false, expr.Vec3{}, expr.Vec3{Z: 1}, nil)
	if len(cands) != 1 || cands[0].Health != 0.6 {
		t.Fatalf("candidates %+v, want entity 2 with the record's health 0.6", cands)
	}
	if got, ok := s.Rate(1, cands[0], nil); !ok || got < 0.5-1e-9 || got > 0.5+1e-9 {
		t.Fatalf("score %v (accepted %v), want 0.5", got, ok)
	}
}
