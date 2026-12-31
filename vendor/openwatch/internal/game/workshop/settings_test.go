// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"strings"
	"testing"
)

// settingsTestExport is a small export in the editor's form, written for the tests (no one's published script).
const settingsTestExport = `settings
{
	main
	{
		Description: "A test {game}: \"quoted\""
	}

	lobby
	{
		Max Team 1 Players: 3
		Map Rotation: Paused
	}

	modes
	{
		disabled Assault
		{
			Score To Win: 2
		}

		Elimination
		{
			Score To Win: 6

			enabled maps
			{
				Watchpoint: Gibraltar
				Hanamura
			}
		}

		General
		{
			Respawn Time Scalar: 0%
		}
	}

	heroes
	{
		General
		{
			Movement Speed: 150%

			Ana
			{
				Health: 10%
			}

			disabled heroes
			{
				Tracer
			}
		}
	}
}

variables
{
	global:
		0: Count
}

rule("settings { not these }")
{
	event
	{
		Ongoing - Global;
	}
}

extensions
{
	Beam Effects
}
`

func TestTheSettingsBlockOfAnExportParses(t *testing.T) {
	s, err := ParseSettings(settingsTestExport)
	if err != nil {
		t.Fatal(err)
	}
	main := s.Block("main")
	if main == nil || len(main.Lines) != 1 {
		t.Fatalf("main %+v", main)
	}
	if k, v, ok := SettingsOption(main.Lines[0]); !ok || k != "Description" || v != `A test {game}: "quoted"` {
		t.Fatalf("description %q %q", k, v)
	}
	if got := strings.Join(s.Block("lobby").Lines, "|"); got != "Max Team 1 Players: 3|Map Rotation: Paused" {
		t.Fatalf("lobby %q", got)
	}
	modes := s.Block("modes")
	if len(modes.Blocks) != 3 || modes.Blocks[0].Name != "disabled Assault" || modes.Blocks[1].Name != "Elimination" {
		t.Fatalf("modes %+v", modes.Blocks)
	}
	maps := modes.Block("Elimination").Block("enabled maps")
	if got := strings.Join(maps.Lines, "|"); got != "Watchpoint: Gibraltar|Hanamura" {
		t.Fatalf("maps %q", got)
	}
	general := s.Block("heroes").Block("general")
	if general.Block("Ana").Lines[0] != "Health: 10%" || general.Block("disabled heroes").Lines[0] != "Tracer" {
		t.Fatalf("heroes %+v", general)
	}
	if ext := s.Block("extensions"); ext == nil || ext.Lines[0] != "Beam Effects" {
		t.Fatalf("extensions %+v", ext)
	}
	if len(s.Blocks) != 5 {
		t.Fatalf("%d blocks: the rule's name was read as settings", len(s.Blocks))
	}
	// The rules still parse beside it (ParseText on the export without its top-level extensions block).
	rules := settingsTestExport[:strings.Index(settingsTestExport, "\nextensions")]
	if sc, err := ParseText(rules); err != nil || len(sc.Rules) != 1 {
		t.Fatalf("ParseText: %v", err)
	}
	if none, err := ParseSettings("rule(\"x\") { event { Ongoing - Global; } }"); err != nil || none != nil {
		t.Fatalf("no settings: %+v, %v", none, err)
	}
}
