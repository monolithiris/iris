// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build windows

package fileutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// entry is one access control entry of an access list in SDDL text.
type entry struct{ kind, flags, rights, account string }

// parseList splits SDDL text of the form D:flags(entry)(entry) into the list's flags and its entries.
func parseList(t *testing.T, text string) (string, []entry) {
	t.Helper()
	rest, ok := strings.CutPrefix(text, "D:")
	if !ok {
		t.Fatalf("not an access list: %q", text)
	}
	flags, rest, found := strings.Cut(rest, "(")
	var entries []entry
	if found {
		for _, item := range strings.Split(strings.TrimSuffix(rest, ")"), ")(") {
			fields := strings.Split(item, ";")
			if len(fields) != 6 {
				t.Fatalf("not an access control entry: %q in %q", item, text)
			}
			entries = append(entries, entry{fields[0], fields[1], fields[2], fields[5]})
		}
	}
	return flags, entries
}

func userSID(t *testing.T) string {
	t.Helper()
	sid, err := currentUser()
	if err != nil {
		t.Fatal(err)
	}
	return sid
}

// accountIn returns how an access list written by Windows names the account with the given SID.
func accountIn(t *testing.T, sid string) string {
	t.Helper()
	text, err := canonical("D:(A;;FA;;;" + sid + ")")
	if err != nil {
		t.Fatal(err)
	}
	if _, entries := parseList(t, text); len(entries) == 1 {
		return entries[0].account
	}
	t.Fatalf("one entry expected in %q", text)
	return ""
}

// checkList fails the test unless the access list of path is, or is not, protected from inheritance as asked, and
// holds exactly the full-access entries for the system and the current user, each with the given entry flags.
func checkList(t *testing.T, path string, protected bool, entryFlags string) {
	t.Helper()
	text, err := listOf(path)
	if err != nil {
		t.Fatal(err)
	}
	flags, entries := parseList(t, text)
	if strings.Contains(flags, "P") != protected {
		t.Errorf("%s: list flags %q, protected should be %v", path, flags, protected)
	}
	missing := map[string]bool{"SY": true, accountIn(t, userSID(t)): true}
	if len(entries) != len(missing) {
		t.Errorf("%s: %d entries in %s", path, len(entries), text)
	}
	for _, e := range entries {
		if e.kind != "A" || e.flags != entryFlags || e.rights != "FA" || !missing[e.account] {
			t.Errorf("%s: unexpected entry %+v in %s", path, e, text)
		}
		delete(missing, e.account)
	}
	if len(missing) != 0 {
		t.Errorf("%s: no entry for %v in %s", path, missing, text)
	}
}

// Catches: another account of this PC reads the admin token, and kicks and bans players with it.
// Oracle: the access list as Windows itself gives it back: none of the groups AU, BU, WD and BA is in it.
func TestMakePrivateLeavesTheFolderAProtectedListForTheSystemAndTheCurrentUser(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "s"+string(rune(0xe9))+"cret folder")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := MakePrivate(dir); err != nil {
		t.Fatal(err)
	}
	checkList(t, dir, true, "OICI")
	text, err := listOf(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range []string{"AU", "BU", "WD", "BA"} {
		if strings.Contains(text, group) {
			t.Errorf("the list holds %s: %s", group, text)
		}
	}
}
