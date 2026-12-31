// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package catalog

import "testing"

func TestAllBuiltInSeasonalEventsRemainIntact(t *testing.T) {
	t.Parallel()

	if len(EventPresets) != 15 {
		t.Fatalf("len(EventPresets) = %d, want 15", len(EventPresets))
	}
	rows := Presets()
	if len(rows) != 15 {
		t.Fatalf("len(Presets()) = %d, want 15", len(rows))
	}
	for _, row := range rows {
		if !row.Available || row.Addon != "" || row.Why != "" {
			t.Errorf("preset %q unexpected row metadata: %+v", row.Name, row)
		}
		def, ok := PresetByName(row.Name)
		if !ok || def.Celebration != row.Celebration {
			t.Errorf("PresetByName(%q) = (%+v, %v)", row.Name, def, ok)
		}
		activeFalse, okF := ActiveEvent([]string{row.Name}, false)
		activeTrue, okT := ActiveEvent([]string{row.Name}, true)
		if !okF || !okT || activeFalse.Celebration != row.Celebration || activeTrue.Celebration != row.Celebration {
			t.Errorf("ActiveEvent(%q) mismatch: (%+v, %v) / (%+v, %v)", row.Name, activeFalse, okF, activeTrue, okT)
		}
	}

	if def, ok := ActiveEvent([]string{"0x105"}, false); !ok || def.Celebration != 0x105 {
		t.Fatalf("raw celebration ActiveEvent = (%+v, %v)", def, ok)
	}
	if _, ok := ActiveEvent([]string{"unknown_event"}, true); ok {
		t.Fatal("unknown event unexpectedly matched")
	}
}
