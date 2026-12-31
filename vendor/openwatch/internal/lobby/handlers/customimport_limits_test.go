// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"fmt"
	"strings"
	"testing"

	"openwatch/internal/game/workshop"
)

func TestCountKeptIterativeHandlesDeepSyntheticTreeAndCapsOutput(t *testing.T) {
	root := &workshop.SettingsBlock{Name: "root"}
	cur := root
	for i := 0; i < 2000; i++ {
		next := &workshop.SettingsBlock{
			Name:  strings.Repeat("n", 32),
			Lines: []string{"k: v"},
		}
		cur.Blocks = []*workshop.SettingsBlock{next}
		cur = next
	}
	sec := &importSection{name: "custom"}
	countKept(root, sec, "")
	if len(sec.kept) == 0 || len(sec.kept) > maxKeptEntries {
		t.Fatalf("unexpected kept count: %d (max %d)", len(sec.kept), maxKeptEntries)
	}
	for _, entry := range sec.kept {
		if len(entry) > maxKeptPrefix+64 {
			t.Fatalf("prefix growth was not capped: entry len %d", len(entry))
		}
	}
}

func TestImportReportEnforcesGlobalKeptAndLineLengthCaps(t *testing.T) {
	rep := &importReport{}
	longLine := strings.Repeat("x", 1024)
	for i := range 20 {
		sec := rep.section(fmt.Sprintf("sec%d", i))
		for range 500 {
			sec.keep("%s", longLine)
		}
	}
	if rep.totalKept > maxKeptEntries {
		t.Fatalf("totalKept = %d, want <= %d", rep.totalKept, maxKeptEntries)
	}
	for _, sec := range rep.sections {
		for _, entry := range sec.kept {
			if len(entry) > maxKeptLine {
				t.Fatalf("kept line len %d exceeds cap %d", len(entry), maxKeptLine)
			}
		}
	}
}
