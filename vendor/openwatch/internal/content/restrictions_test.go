// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"encoding/hex"
	"slices"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/jamgroups"
)

// Catches: a slot or a value where the client does not read it (41604 +0x78 {+0x0 u64 value, +0x8 u32 slot}), a silence's
// end not in Unix milliseconds, a silence for ever or a ban for the season not all ones, or a lifted slot not cleared
// (41605 +0x78) while a held one is.
func TestTheRestrictionsAreTheClientsTable(t *testing.T) {
	f := newFixture(t)
	schemas, err := readSchemas()
	if err != nil {
		t.Fatal(err)
	}
	season := f.content.Ranked.Current().Number
	cases := []struct {
		name    string
		p       *accounts.Profile
		set     string // 41604's body: the count, then each slot's u64 value and u32 slot
		cleared []uint64
	}{
		{"none", &accounts.Profile{}, "00000000", []uint64{SlotSilence, SlotCompBan}},
		{"a silence of an hour", &accounts.Profile{SilencedUntil: int64(now) + 3600}, "01000000803e9318a301000004000000", []uint64{SlotCompBan}},
		{"a silence that is over", &accounts.Profile{SilencedUntil: int64(now) - 1}, "00000000", []uint64{SlotSilence, SlotCompBan}},
		{"a silence for ever and a ban for the season", &accounts.Profile{SilencedUntil: accounts.Forever, CompBanSeason: season},
			"02000000ffffffffffffffff04000000ffffffffffffffff08000000", nil},
		{"a ban of another season", &accounts.Profile{CompBanSeason: season + 1}, "00000000", []uint64{SlotSilence, SlotCompBan}},
	}
	for _, c := range cases {
		body, err := schemas.Encode(jamgroups.Restrictions, 41604, f.content.Restrictions(c.p))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := hex.EncodeToString(body); got != c.set {
			t.Errorf("%s: 41604 %s, want %s", c.name, got, c.set)
		}
		var cleared []uint64
		for _, m := range f.content.restrictionMessages(c.p) {
			if m.ID == 41605 {
				if _, err := schemas.Encode(m.CRC, m.ID, m.Value); err != nil {
					t.Fatalf("%s: %v", c.name, err)
				}
				cleared = append(cleared, m.Value["+0x78"].(uint64))
			}
		}
		if !slices.Equal(cleared, c.cleared) {
			t.Errorf("%s: 41605 clears %v, want %v", c.name, cleared, c.cleared)
		}
	}
}

// Catches: the silence flag not at 20811 +0x80, where the client reads it for its silence popup, +0x81 set, which would
// refuse every line the client sends, or the voice switches +0x88 and +0x89 off, which leave push to talk without a mic.
func TestTheSilenceFlagIsOnWhileSilenced(t *testing.T) {
	f := newFixture(t)
	schemas, err := readSchemas()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		p    *accounts.Profile
		body string // the u64, then the five bools packed in one byte, +0x80 the lowest bit
	}{
		{"none", &accounts.Profile{}, "000000000000000018"},
		{"a silence of an hour", &accounts.Profile{SilencedUntil: int64(now) + 3600}, "000000000000000019"},
		{"a silence that is over", &accounts.Profile{SilencedUntil: int64(now) - 1}, "000000000000000018"},
	} {
		body, err := schemas.Encode(jamgroups.Lobby, 20811, f.content.SilenceFlag(c.p))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := hex.EncodeToString(body); got != c.body {
			t.Errorf("%s: 20811 %s, want %s", c.name, got, c.body)
		}
	}
}
