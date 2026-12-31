// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/match"
	"openwatch/internal/switches"
)

// TestTheCorrectionFlagSetsTheSwitchAtStart: the configuration's correction mode is the switch OW174_CORRECTION as the
// server starts, over the one an earlier run kept; with none given the kept one stays, and with none kept it is always.
func TestTheCorrectionFlagSetsTheSwitchAtStart(t *testing.T) {
	t.Parallel()
	s := switches.New(match.SwitchNames())
	if err := startCorrection(s, Config{}); err != nil || s.Lookup(bodyscript.EnvCorrection) != "always" {
		t.Fatalf("nothing given or kept: %v, the switch %q; want always", err, s.Lookup(bodyscript.EnvCorrection))
	}
	if err := s.Set(bodyscript.EnvCorrection, "off"); err != nil {
		t.Fatal(err)
	}
	if err := startCorrection(s, Config{}); err != nil || s.Lookup(bodyscript.EnvCorrection) != "off" {
		t.Fatalf("no mode given: %v, the switch %q; want the kept off", err, s.Lookup(bodyscript.EnvCorrection))
	}
	if err := startCorrection(s, Config{Correction: "always"}); err != nil || s.Lookup(bodyscript.EnvCorrection) != "always" {
		t.Fatalf("--correction always: %v, the switch %q", err, s.Lookup(bodyscript.EnvCorrection))
	}
}
