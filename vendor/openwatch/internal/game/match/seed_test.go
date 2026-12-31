// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/version"
)

// switchLookup is a switch lookup over a fixed set of values.
func switchLookup(values map[string]string) *bodyscript.Settings {
	return bodyscript.NewSettings(func(name string) string { return values[name] })
}

// TestAMatchLogsItsSeedBuildAndSwitches: a match made with no seed draws its own from the system's source and names it, the
// build it runs on and the switches set at its making, in the server's log and in its input recording's first line, so a
// recording holds what a replay needs to play the same match.
func TestAMatchLogsItsSeedBuildAndSwitches(t *testing.T) {
	log := &linesLog{}
	a := newBenchWith(t, practice([2]int{1, 0}), func(d *Deps) {
		d.Settings.VoiceSeed = 0
		d.Settings.Body = switchLookup(map[string]string{bodyscript.EnvGodMode: "on"})
		d.Log = log
	})
	if a.m.seed == 0 {
		t.Fatal("the match has no seed")
	}
	want := fmt.Sprintf("seed %d (%s=%d replays it), build %s, switches %s=on", a.m.seed, bodyscript.EnvSeed, a.m.seed,
		version.Commit, bodyscript.EnvGodMode)
	if log.count(want) != 1 {
		t.Errorf("no log line %q in %q", want, log.lines)
	}
	line := a.m.matchLine()
	if line["seed"] != strconv.FormatUint(a.m.seed, 10) || line["build"] != version.Commit {
		t.Errorf("the recording's first line %v does not name the seed %d and the build %s", line, a.m.seed, version.Commit)
	}
	if sw, _ := line["switches"].(map[string]string); sw[bodyscript.EnvGodMode] != "on" || len(sw) != 1 {
		t.Errorf("the recording's first line names the switches %v", line["switches"])
	}
}

// TestASeedGivenStartsTheMatchOnIt: OW174_SEED, set when the match is made, is its seed, the one every draw of the match is
// seeded from (the scripts' stream, the encounter, the units, the bots' heroes, the voice lines), as Settings.VoiceSeed is.
func TestASeedGivenStartsTheMatchOnIt(t *testing.T) {
	for _, text := range []string{"12345", "0x3039", " 12345 "} {
		a := newBenchWith(t, practice([2]int{1, 0}), func(d *Deps) {
			d.Settings.VoiceSeed = 0
			d.Settings.Body = switchLookup(map[string]string{bodyscript.EnvSeed: text})
		})
		if a.m.seed != 12345 || a.m.deps.Settings.VoiceSeed != 12345 {
			t.Errorf("%s=%q: the match's seed is %d, its deps' %d", bodyscript.EnvSeed, text, a.m.seed, a.m.deps.Settings.VoiceSeed)
		}
	}
	a := newBenchWith(t, practice([2]int{1, 0}), func(d *Deps) {
		d.Settings.VoiceSeed = 0
		d.Settings.Body = switchLookup(map[string]string{bodyscript.EnvSeed: "seven"})
	})
	if a.m.seed == 0 || a.m.deps.Settings.VoiceSeed != 0 {
		t.Errorf("a seed that is no number: the match's seed is %d, its deps' %d", a.m.seed, a.m.deps.Settings.VoiceSeed)
	}
	b := newBenchWith(t, practice([2]int{1, 0}), func(d *Deps) { d.Settings.VoiceSeed = 7 })
	if b.m.seed != 7 {
		t.Errorf("Settings.VoiceSeed 7: the match's seed is %d", b.m.seed)
	}
	if !strings.Contains(bodyscript.Helps[bodyscript.EnvSeed].Text, "seed") {
		t.Errorf("%s has no help", bodyscript.EnvSeed)
	}
}
