// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"fmt"
	"strings"
	"testing"
)

func TestParseSettingsRejectsExcessiveNesting(t *testing.T) {
	depth := maxSettingsDepth + 5
	var b strings.Builder
	b.WriteString("settings {\n")
	for i := 0; i < depth; i++ {
		b.WriteString("a {\n")
	}
	b.WriteString("k: v\n")
	for i := 0; i < depth; i++ {
		b.WriteString("}\n")
	}
	b.WriteString("}\n")

	if _, err := ParseSettings(b.String()); err == nil || !strings.Contains(err.Error(), "nesting deeper than") {
		t.Fatalf("expected nesting depth error, got %v", err)
	}
}

func TestParseSettingsRejectsExcessiveBlockCount(t *testing.T) {
	var b strings.Builder
	b.WriteString("settings {\n")
	for i := 0; i <= maxSettingsBlocks; i++ {
		b.WriteString("x {}\n")
	}
	b.WriteString("}\n")

	if _, err := ParseSettings(b.String()); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("expected block count error, got %v", err)
	}
}

func TestParseSettingsAllowsValidDepth(t *testing.T) {
	src := "settings {\nmain {\nDescription: \"ok\"\n}\nlobby {\nMax Team 1 Players: 6\n}\n}\n"
	top, err := ParseSettings(src)
	if err != nil {
		t.Fatalf("ParseSettings valid: %v", err)
	}
	if top == nil || top.Block("main") == nil || top.Block("lobby") == nil {
		t.Fatalf("missing expected blocks: %+v", top)
	}
}

func TestParseTextRejectsMultipleTopSettingsBlocksAndSharedBudget(t *testing.T) {
	// More than maxTopSettingsBlocks top-level settings blocks must fail.
	var many strings.Builder
	for i := 0; i <= maxTopSettingsBlocks; i++ {
		many.WriteString("settings { main {} }\n")
	}
	if _, err := ParseText(many.String()); err == nil {
		t.Fatal("expected excess top-level settings blocks to be rejected")
	}

	// Cumulative inner blocks across allowed top-level settings blocks must respect maxSettingsBlocks.
	var split strings.Builder
	per := maxSettingsBlocks/2 + 2
	for b := 0; b < 2; b++ {
		split.WriteString("settings {\n")
		for i := 0; i < per; i++ {
			split.WriteString("x {}\n")
		}
		split.WriteString("}\n")
	}
	if _, err := ParseText(split.String()); err == nil {
		t.Fatal("expected cumulative settings block budget overflow to be rejected")
	}
}

func TestParseTextRejectsExcessiveWorkshopVariables(t *testing.T) {
	var src strings.Builder
	src.WriteString("variables {\nglobal:\n")
	for i := 0; i <= maxWorkshopVars; i++ {
		fmt.Fprintf(&src, "%d: v%d\n", i, i)
	}
	src.WriteString("}\n")
	if _, err := ParseText(src.String()); err == nil {
		t.Fatal("expected excessive workshop variables to be rejected")
	}
}
