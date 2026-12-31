// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package accounts

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

// A new account has neither tutorial flag of the progression record (24300 +0x78, +0x79), so the client offers the tutorial;
// a profile saved before the flags were kept loads with both set, as the server always sent them.
// Catches: every account sent as trained again, or old profiles sent the tutorial prompt.
func TestANewAccountHasNotDoneTheTutorialButAnOldProfileHas(t *testing.T) {
	t.Parallel()
	if p := New(); p.TutorialOffered || p.TutorialDone {
		t.Fatalf("a new account: offered %v done %v, want neither", p.TutorialOffered, p.TutorialDone)
	}
	if p := Default(); !p.TutorialOffered || !p.TutorialDone {
		t.Fatalf("an old profile: offered %v done %v, want both", p.TutorialOffered, p.TutorialDone)
	}
}

func TestHeroSwitchTrainingFollowsTheTutorialOnlyForOldProfiles(t *testing.T) {
	t.Parallel()
	if New().HeroSwitchTrainingDone {
		t.Fatal("a new account already completed hero switch training")
	}
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{`{}`, true},
		{`{"tutorial_done":false}`, false},
		{`{"tutorial_done":false,"hero_switch_training_done":true}`, true},
		{`{"tutorial_done":true,"hero_switch_training_done":false}`, false},
	} {
		var p Profile
		if err := json.Unmarshal([]byte(tc.raw), &p); err != nil {
			t.Fatal(err)
		}
		if p.HeroSwitchTrainingDone != tc.want {
			t.Errorf("%s: trained %t, want %t", tc.raw, p.HeroSwitchTrainingDone, tc.want)
		}
	}
}

// A profile file holding a balance the client cannot read (an i32) loads with it held to the limit, so the login's 24300 still
// builds. Catches: a live profile with 10000000000000 competitive points that failed every 24300, 24308 and 20807 (2026-11-28).
func TestALoadedBalancePastTheLimitIsHeldToIt(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "p.json")
	p := New()
	p.CompPoints, p.Credits, p.LeagueTokens = 10000000000000, -5, 7
	if err := p.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadOrCreate(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.CompPoints != MaxBalance || loaded.Credits != 0 || loaded.LeagueTokens != 7 {
		t.Fatalf("loaded: comp %d credits %d tokens %d, want %d 0 7", loaded.CompPoints, loaded.Credits, loaded.LeagueTokens, MaxBalance)
	}
}
