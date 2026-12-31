// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/stu/stuname"
)

// fx10Made holds one made entity's pools (Symmetra's Photon Barrier: 4000 health from its definition's 0xC7).
type fx10Made struct{ Made }

func (fx10Made) Pools(entity uint32) (now, most [3]float64, ok bool) {
	if entity != 0x77 {
		return now, most, false
	}
	return [3]float64{4000}, [3]float64{4000}, true
}

// STUConfigVarGetEntityCombinedMaxHealth answers the maximum health of any entity m_entity names:
// a made entity's from its pools, the body's own from its pools once they exist; unknown entities stay unanswered.
func TestMaxHealthAnswersMadeAndOwnPools(t *testing.T) {
	t.Parallel()
	w := &BodyWorld{body: 0x10, Made: fx10Made{}}
	if v, ok := w.Fact(stuname.STUConfigVarGetEntityCombinedMaxHealth, 0x77, nil, nil); !ok || v != 4000.0 {
		t.Fatalf("made barrier: %v %v, want 4000", v, ok)
	}
	if v, ok := w.Fact(stuname.STUConfigVarGetEntityCombinedMaxHealth, 0x99, nil, nil); ok {
		t.Fatalf("unknown entity answered %v", v)
	}
	w.Pools, w.HasPools = Pools{Most: [3]float64{200, 100, 0}}, true
	if v, ok := w.Fact(stuname.STUConfigVarGetEntityCombinedMaxHealth, 0x10, nil, nil); !ok || v != 300.0 {
		t.Fatalf("own: %v %v, want 300", v, ok)
	}
}

// fx10Facts holds a player's entity 0x30 (no health component) and nothing else.
func fx10Facts(entity uint32) (EntityFacts, bool) { return EntityFacts{}, entity == 0x30 }

// Catches: a held entity without a health component left unanswered. The client's helper masks the component
// pointer and, null, writes 0 and succeeds: the body before its first
// HealthPool state and a player's entity are 0; an entity the world does not hold still fails.
func TestMaxHealthOfAHeldEntityWithoutAHealthComponentIsZero(t *testing.T) {
	t.Parallel()
	none := func(uint32) (Pools, bool) { return Pools{}, false }
	w := &BodyWorld{body: 0x10, Made: fx10Made{}, FilterFacts: fx10Facts, BodyPools: none}
	if v, ok := w.Fact(stuname.STUConfigVarGetEntityCombinedMaxHealth, 0x10, nil, nil); !ok || v != 0.0 {
		t.Errorf("own body before its pools: %v %v, want 0", v, ok)
	}
	if v, ok := w.Fact(stuname.STUConfigVarGetEntityCombinedMaxHealth, 0x30, nil, nil); !ok || v != 0.0 {
		t.Errorf("a player's entity: %v %v, want 0", v, ok)
	}
	if v, ok := w.Fact(stuname.STUConfigVarGetEntityCombinedMaxHealth, 0x99, nil, nil); ok {
		t.Errorf("an entity the world does not hold answered %v", v)
	}
	w.BodyPools = nil
	if v, ok := w.Fact(stuname.STUConfigVarGetEntityCombinedMaxHealth, 0x30, nil, nil); ok {
		t.Errorf("a world that knows no body's pools answered %v for a player's entity", v)
	}
}
