// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/commands"
)

// A command's searches, rays and casts (cappedCommandView: searchView, inCommandView) draw the others no further back than the rewind
// cap, as its shots do: a 300 ms claim at frame 1000 of 16 ms frames is tested at 984.375 under the 250 ms cap, at 981.25 with the
// switch off, as is a ray's hard-point aim (inOwnCommandView) and a cast (inCommandView). Its place reads (commandView: seenFacts)
// keep the whole claim, 981.25. Catches: a damaging search or
// ray left at the whole claim, so it hit a target behind the cover its own client had already reached (review of #405); and the
// place reads capped too, which put Mercy's Guardian Angel flight off her client's (review of #415, s93's 300 ms cases).
func TestACommandsSearchesAreRewoundNoFurtherThanTheRewindCap(t *testing.T) {
	command := commands.Command{Frame: 1000, Extra: 300, Subframe: 255}
	for value, want := range map[string]float64{"": 984.375, "off": 981.25, "400": 981.25} {
		m := &Match{deps: &Deps{Settings: Settings{Body: bodyscript.NewSettings(func(name string) string {
			if name == bodyscript.EnvRewindCap {
				return value
			}
			return ""
		})}}}
		p := &Player{m: m, body: 7, hasBody: true, inCommand: true, lastCommand: &command, quanta: 16000}
		m.players = []*Player{p}
		if _, tick, ok := m.cappedCommandView(7); !ok || tick != want {
			t.Errorf("%s=%q: the command's searches see tick %v (%v), want %v", bodyscript.EnvRewindCap, value, tick, ok, want)
		}
		var aim, cast float64
		m.inOwnCommandView(p, func() { aim = m.seenAt.tick })
		m.inCommandView(7, func() { cast = m.seenAt.tick })
		if aim != want || cast != want {
			t.Errorf("%s=%q: the hard-point aim sees tick %v and the cast %v, want %v", bodyscript.EnvRewindCap, value, aim, cast, want)
		}
		if _, tick, ok := m.commandView(7); !ok || tick != 981.25 {
			t.Errorf("%s=%q: the command's place reads see tick %v (%v), want the whole claim 981.25", bodyscript.EnvRewindCap, value, tick, ok)
		}
	}
}

// The rewind cap is read once a tick: a change of OW174_REWIND_CAP holds from the next tick on. Catches: the setting parsed on
// every shot, search and ray (review of #415), or a change that never lands.
func TestTheRewindCapIsReadOnceATick(t *testing.T) {
	value := "200"
	m := &Match{deps: &Deps{Settings: Settings{Body: bodyscript.NewSettings(func(name string) string {
		if name == bodyscript.EnvRewindCap {
			return value
		}
		return ""
	})}}}
	if got := m.rewindCap(); got != 0.2 {
		t.Fatalf("the cap is %v s, want 0.2", got)
	}
	value = "off"
	if got := m.rewindCap(); got != 0.2 {
		t.Errorf("the cap changed within the tick: %v s, want 0.2 until the next tick", got)
	}
	m.tick++
	if got := m.rewindCap(); got != 0 {
		t.Errorf("the cap is %v s on the next tick, want 0 (off)", got)
	}
}
