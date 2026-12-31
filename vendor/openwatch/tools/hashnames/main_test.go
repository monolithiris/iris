// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// Catches: a generated file edited by hand, or a table row added without rerunning the generator.
func TestTheGeneratedFilesMatchTheTable(t *testing.T) {
	files, err := generate("../..")
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range files {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want) {
			t.Errorf("%s is not what the table gives: run python tools/go.py run ./tools/hashnames", path)
		}
	}
}

// Catches: a row with an unknown kind, a short or bare hash, or a name a package already has, read as valid.
func TestTheTableRefusesABadRow(t *testing.T) {
	for _, bad := range []string{
		"nope,0x00000001,A,",
		"ux,00000001,A,",
		"ux,0x100000000,A,",
		"ux,0x00000001,A,\nux,0x00000002,A,",
	} {
		if _, err := readTable(strings.NewReader("kind,hash,name,note\n" + bad)); err == nil {
			t.Errorf("%q: read without an error", bad)
		}
	}
}
