// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"fmt"
	"strings"
	"testing"

	"openwatch/internal/gamehost"
)

// Catches: a refusal that clears in seconds telling its players to wait for a match to end, and the kinds of a full server all
// reading the same. The game server wraps each kind with its figures.
func TestEachRefusalSaysWhenThereIsRoom(t *testing.T) {
	kinds := []struct {
		err     error
		seconds bool
	}{
		{gamehost.ErrAtCapacity, false},
		{gamehost.ErrMatchLimit, false},
		{gamehost.ErrNoCores, false},
		{gamehost.ErrNoMemory, false},
		{gamehost.ErrBusy, true},
	}
	seen := map[string]bool{}
	for _, k := range kinds {
		for _, queued := range []bool{false, true} {
			text := refusalText(fmt.Errorf("%w: 3 matches", k.err), queued, false)
			if seen[text] {
				t.Errorf("%v, queued %v: %q is another kind's", k.err, queued, text)
			}
			seen[text] = true
			if !strings.Contains(text, "full") || queued != strings.Contains(text, "queue") {
				t.Errorf("%v, queued %v: %q", k.err, queued, text)
			}
			if k.seconds != strings.Contains(text, "few seconds") || k.seconds == strings.Contains(text, "match has ended") {
				t.Errorf("%v, queued %v: %q does not say when there is room", k.err, queued, text)
			}
			const noRoom = " There is no room even with admin priority: no other match can be cancelled for yours."
			if admin := refusalText(fmt.Errorf("%w: 3 matches", k.err), queued, true); strings.Replace(admin, noRoom, "", 1) != text || admin == text {
				t.Errorf("%v, queued %v: an admin reads %q", k.err, queued, admin)
			}
		}
	}
	if text := refusalText(fmt.Errorf("timeout"), false, true); text != "" {
		t.Errorf("a failure of a match asked for alone: %q", text)
	}
}
