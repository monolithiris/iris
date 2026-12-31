// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package logx

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheLogFileNamesEachGUID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.log")
	l, err := Open(io.Discard, path)
	if err != nil {
		t.Fatal(err)
	}
	l.Infof("game message 1361 hero 02E0000000000003")
	l.Close()
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "game message 1361 (PickHero)") || !strings.Contains(string(b), "hero 02E0000000000003 (Tracer)") {
		t.Fatalf("the log file holds %q, want the asset names beside their GUIDs", b)
	}
}
