// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"math"
	"testing"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
)

func TestLoginIncludesUnsavedPlayerSettings(t *testing.T) {
	c := newFixture(t).content
	p := newPlayer()
	const subtitleMode = 0xE07F5E
	for _, mode := range []int{0, 3} {
		if mode != 0 {
			SetSavedValue(p, subtitleMode, mode)
			SetSavedValue(p, 0xE01E48, 0)
		}
		saved := len(SavedValues(p))
		settings, err := c.Player.Settings(p)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := c.schemas.Encode(jamgroups.Lobby, 20802, settings)
		if err != nil {
			t.Fatal(err)
		}
		back, err := c.schemas.Decode(jamgroups.Lobby, 20802, raw, true)
		if err != nil {
			t.Fatal(err)
		}
		got := make(map[uint64]uint64)
		for _, v := range jamcodec.ListAt(back, "+0x130") {
			entry := v.(Message)
			key := jamcodec.UintAt(entry, "+0x8")
			if _, duplicate := got[key]; duplicate {
				t.Fatalf("duplicate setting %#x", key)
			}
			got[key] = jamcodec.UintAt(entry, "+0x0")
		}
		want := map[uint64]uint64{subtitleMode: uint64(mode), 0xE0614D: 1, 0xE068D2: uint64(math.Float32bits(1))}
		if mode != 0 {
			want[0xE01E48] = 0
		}
		for key, value := range want {
			if n, ok := got[key]; !ok || n != value {
				t.Errorf("setting %#x = %#x, present %t, want %#x", key, n, ok, value)
			}
		}
		if len(SavedValues(p)) != saved {
			t.Fatal("login wrote defaults to the profile")
		}
	}
}

// Catches: a player who never saved the Voice Chat options getting team and group voice off, so the client never joins a
// voice channel, where the game's own defaults have them all on. A saved choice stays the player's.
func TestNeverSavedVoiceOptionsAreTheGamesDefaults(t *testing.T) {
	c := newFixture(t).content
	flags := []string{"+0x0", "+0x1", "+0x2", "+0x3", "+0x4"}
	value, err := c.Player.Settings(newPlayer())
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range flags {
		if on, _ := value["+0x108"].(Message)[flag].(bool); !on {
			t.Fatalf("never saved: voice %s is off", flag)
		}
	}
	p := newPlayer()
	p.Settings["+0x108"] = Message{"+0x0": false, "+0x1": false, "+0x2": false, "+0x3": false, "+0x4": true}
	if value, err = c.Player.Settings(p); err != nil {
		t.Fatal(err)
	}
	for _, flag := range flags[:4] {
		if on, _ := value["+0x108"].(Message)[flag].(bool); on {
			t.Fatalf("saved off: voice %s is on", flag)
		}
	}
}
