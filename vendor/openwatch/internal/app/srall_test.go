// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/accounts"
)

// A change whose save fails leaves the live profile as it was: the profile and its file never disagree. Catches: the live
// profile set before the save and kept when the save failed (an SR the file never got).
func TestAProfileWhoseSaveFailsKeepsItsOldValues(t *testing.T) {
	account := &accounts.Account{Name: "Ana", Profile: &accounts.Profile{Level: 7},
		Path: filepath.Join(t.TempDir(), "missing", "Ana.json")} // no such folder: the write fails
	work := account.Profile.Clone()
	work.Level = 8
	if err := keepProfile(account, work); err == nil {
		t.Fatal("the save into a missing folder did not fail")
	}
	if account.Profile.Level != 7 {
		t.Errorf("level %d after the failed save, want the old 7", account.Profile.Level)
	}
	account.Path = filepath.Join(t.TempDir(), "Ana.json")
	if err := keepProfile(account, work); err != nil || account.Profile.Level != 8 {
		t.Errorf("a save that works: level %d, %v; want 8", account.Profile.Level, err)
	}
}

// sr.all stops at the first account it cannot set and says which accounts it set before it. Catches: an error that named the
// failing account alone, so the operator could not tell which accounts already had the new SR.
func TestSettingEveryAccountSaysWhichWereSet(t *testing.T) {
	broken := errors.New("disk full")
	set := func(name string) error {
		if name == "Cid" {
			return broken
		}
		return nil
	}
	updated, err := setEach([]string{"Ana", "Bea", "Cid", "Dot"}, set)
	if !errors.Is(err, broken) || !slices.Equal(updated, []string{"Ana", "Bea"}) {
		t.Fatalf("updated %v, %v; want Ana and Bea and the disk error", updated, err)
	}
	if msg := err.Error(); !strings.Contains(msg, `"Cid"`) || !strings.Contains(msg, "2 of 4") || !strings.Contains(msg, "Ana, Bea") {
		t.Errorf("the error %q does not name the failing account and the two set", msg)
	}
	if updated, err := setEach([]string{"Ana", "Bea"}, set); err != nil || len(updated) != 2 {
		t.Errorf("all set: %v %v", updated, err)
	}
}
