// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/runtime"
)

// The payload lists made without a map are what the map's sorted list is.
func TestPayloadItemsAsTheMap(t *testing.T) {
	a := &Ability{Flags: 5, cur: 1.5, rate: 2, last: 7}
	b := &logicalButton{Base: runtime.Base{State: &runtime.State{}}}
	b.Counter = 3
	for _, h := range []interface {
		Payload() runtime.Payload
		PayloadItems() []runtime.PayloadItem
	}{a, b, &WeaponVolley{Base: runtime.Base{State: &runtime.State{Counter: 4, Start: 90}}, Offset: 2, Volleys: 3},
		&pulser{Base: runtime.Base{State: &runtime.State{}}, pulses: 6}, &anim{Base: runtime.Base{State: &runtime.State{Counter: 8}}}} {
		if got, want := h.PayloadItems(), runtime.PayloadItemsOf(h.Payload()); !slices.Equal(got, want) {
			t.Fatalf("%T: %v, the map's %v", h, got, want)
		}
	}
	for top := range 2 {
		for under := range 2 {
			st := &stackState{top: top == 1, under: under == 1}
			if got, want := st.PayloadItems(), runtime.PayloadItemsOf(st.Payload()); !slices.Equal(got, want) {
				t.Fatalf("stack %d %d: %v, the map's %v", top, under, got, want)
			}
		}
	}
}
