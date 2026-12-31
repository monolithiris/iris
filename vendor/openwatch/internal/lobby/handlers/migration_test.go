// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"testing"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
)

func TestConsoleLinkStatusReturnsNoLinks(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	p := f.login("Alpha")
	for range 2 {
		p.Send(jamgroups.MigrationOut, 60002, jamcodec.Message{})
		status := p.Expect(jamgroups.Migration, 59902)
		if links := jamcodec.ListAt(status.Value, "+0x80"); len(links) != 0 {
			t.Fatalf("console link status lists %d links, want none", len(links))
		}
	}
}
