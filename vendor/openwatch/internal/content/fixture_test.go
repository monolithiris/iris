// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"os"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/jamcodec"
)

const (
	dataDir = "../../data"
	now     = 1_800_000_000.0 // the clock of the tests
)

// firstPick always picks the first of a list.
func firstPick(int) int { return 0 }

type fixture struct {
	content *Content
}

func fixedClock() float64 { return now }

var identity = Identity{AccountLo: 0x1C2A69FB, Session: [2]uint64{7, 1}, PartyID: [2]uint64{11, 12}, PartyEntity: [2]uint64{13, 14}}

// readSchemas loads the lobby message schemas.
func readSchemas() (*jamcodec.Schemas, error) {
	raw, err := os.ReadFile(dataDir + "/schemas_174.json")
	if err != nil {
		return nil, err
	}
	return jamcodec.Load(raw)
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	items, err := catalog.LoadItems(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := readSchemas()
	if err != nil {
		t.Fatal(err)
	}
	content, err := New(schemas, items, fixedClock, firstPick, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{content}
}
