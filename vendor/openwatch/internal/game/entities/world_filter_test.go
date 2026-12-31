// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/data"
)

// Catches: a made entity's filter test answering "not settled" for a party that is no entity, where the client's
// answers 0 for a candidate it finds in no entity map whenever a filter is set, and 1 with no filter record
// , as the bodies' world now does and combat's modifier answer (11b2de571) does.
func TestAMadeEntitysFilterTestRefusesAPartyThatIsNoEntity(t *testing.T) {
	w := &entityWorld{}
	if pass, known := w.PassesFilter(data.Object{"m_acceptBitmask": 1}, 0, nil); pass || !known {
		t.Errorf("a filter on the invalid id: pass %v known %v, want refused and settled", pass, known)
	}
	if pass, known := w.PassesFilter(nil, 0, nil); !pass || !known {
		t.Errorf("no filter on the invalid id: pass %v known %v, want passed and settled", pass, known)
	}
}
