// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
)

func TestUnavailableLeaderboardDoesNotOpenUnrelatedProfiles(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	viewer := f.login("Viewer")
	path := filepath.Join(f.h.Dir, "profiles", "Unrelated.json")
	const malformed = "{"
	if err := os.WriteFile(path, []byte(malformed), 0o600); err != nil {
		t.Fatal(err)
	}
	const key, page = 0x0001000000000001, 7
	viewer.Send(jamgroups.LeaderboardOut, 39100, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": key, "+0x8": page}})
	response := jamcodec.MessageAt(viewer.Expect(jamgroups.Profiles, 39000).Value, "+0x78")
	request := jamcodec.MessageAt(response, "+0x18")
	if len(jamcodec.ListAt(response, "+0x0")) != 0 || jamcodec.UintAt(request, "+0x0") != key || jamcodec.UintAt(request, "+0x8") != page {
		t.Fatalf("unavailable board response = %v, want an empty page with the original key and page", response)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != malformed {
		t.Fatalf("unavailable board changed an unrelated profile to %d bytes: %v", len(data), err)
	}
}
