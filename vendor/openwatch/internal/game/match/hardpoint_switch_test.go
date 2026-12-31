// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// Torbjörn's holstered-weapon switch 0x168C n62 (state 32, STUConfigVarGetEntityHasHardPoint HasHardPoint of his own body, hard point 0x10) begins
// the holstered weapon's CosmeticEntity (state 9) while the forge hammer is not current. A polled switch whose native is not
// trusted is kept from the client (driver sendsState), so the client, which runs it on at every swap, had it ended by the
// next server frame: live key key-0006-901 (2026-11-14) C 2625 +32, C 2626 -32, the server's P never ends it. The client's
// evaluator looks the entity up (vt+0x168) and reads its model's hard points (component 4), so of an
// entity the owner's client holds it answers as the server does (runtime.heldNatives); the same key began state 9 from it
// on both sides (true both).
// Catches: STUConfigVarGetEntityHasHardPoint about the body counting as untrusted.
func TestTorbjornsHolsteredWeaponSwitchIsSent(t *testing.T) {
	t.Parallel()
	s, _ := deployRun(t, "Torbjörn", 0, false, false, 0.2)
	script := s.order[0].Script()
	snap := script.Snapshot()
	for _, in := range script.Comp.Instances() {
		if in.Graph.Index != 0x168C {
			continue
		}
		for _, st := range in.States() {
			if st.Index != 32 {
				continue
			}
			if !st.Active || !st.Natives[expr.HasHardPointClass+runtime.HeldSuffix] {
				t.Fatalf("state 32 active %v natives %v: want on, asking the body's hard point", st.Active, st.Natives)
			}
			if info, ok := snap.States.Get(driver.StateKey{in.ID, st.Index}); !ok || !info.Active {
				t.Fatalf("state 32 (natives %v) is on on the server but not sent", st.Natives)
			}
			return
		}
	}
	t.Fatal("Torbjörn has no 0x168C state 32")
}
