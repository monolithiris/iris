// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strings"
	"testing"
)

// Catches: a thrown device that sticks to its own thrower. Junkrat's Concussion Mine (shift) makes 0x0F9B, whose graph 0x096B
// runs the stick state n57 when it is made (at his hand, inside his capsule); the match answered his body, the tag test n65 was
// false and n54/n55 killed the mine (ModifyHealth 9999) 0.13 s after the throw: no mine ever stood (me5 sweep). The mine must
// still stand 3 s after the throw. Fails with a stick state that answers a body its sphere touches (nz: no body is answered), without combat.keepStopped keeping
// the entity when the flight ends, and without entityWorld answering STUConfigVarGetProjectileOwner (096B n61/n62: null -> Wait 1 -> explode).
func TestJunkratsMineDoesNotStickToHimAndDie(t *testing.T) {
	t.Parallel()
	made := deployProbe(t, "Junkrat", btnShift, false, false, 3)
	for _, m := range made {
		if strings.HasPrefix(m, "0F9B[") {
			return
		}
	}
	t.Fatalf("Junkrat: 3 s after his shift the made entities are %v, want his mine 0F9B[096B:..] standing", made)
}
