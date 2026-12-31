// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"testing"

	"openwatch/internal/game/guidname"
)

func TestRoleWaitSecondsScalesWithQueue(t *testing.T) {
	t.Parallel()
	cases := []struct {
		queued, want int
	}{
		{0, 0},
		{1, 60},
		{2, 120},
		{10, 600},
		{20, 1200},
		{21, waitOverCapSeconds},
	}
	for _, c := range cases {
		if got := RoleWaitSeconds(c.queued); got != c.want {
			t.Errorf("RoleWaitSeconds(%d) = %d, want %d", c.queued, got, c.want)
		}
	}
}

func TestWaitTimesPayload(t *testing.T) {
	t.Parallel()
	msg := WaitTimes([]RoleWait{
		{Role: flexRole, Seconds: 120},
		{Role: guidname.IdentifierTank, Seconds: 60},
		{Role: guidname.IdentifierSupport, Seconds: 0},
		{Role: guidname.IdentifierDamage, Seconds: waitOverCapSeconds},
	})
	list, _ := msg["+0x78"].(Message)["+0x0"].(Message)["+0x0"].([]any)
	if len(list) != 4 {
		t.Fatalf("got %d role records", len(list))
	}
	tank := list[1].(Message)
	if tank["+0x18"] != 60 || tank["+0x20"] != 0 || tank["+0x39"] != false {
		t.Errorf("tank record %+v", tank)
	}
}
