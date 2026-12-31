// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/combat"

	"openwatch/internal/game/world"
)

// TestABodyWhoseKeptFramesAreAllNewerIsShownByItsOldest (review of #406): when the commands jumped past the shown frame, so every
// kept record is newer than it, the others are shown the oldest kept record, not the body as it is now, which would step it
// forward and then back when the next tick's shown frame finds a kept one.
func TestABodyWhoseKeptFramesAreAllNewerIsShownByItsOldest(t *testing.T) {
	oldest, newest := &world.Movement{}, &world.Movement{}
	p := &Player{body: 7, shownRing: []shownRecord{{frame: 10, body: 7, record: oldest}, {frame: 11, body: 7, record: newest}}}
	if got := p.shownAt(8); got != oldest {
		t.Errorf("shown at frame 8 with frames 10 and 11 kept: %p, want the oldest %p (newest %p, nil: the body now)", got, oldest, newest)
	}
	if got := p.shownAt(10); got != oldest {
		t.Errorf("shown at frame 10: %p, want frame 10's %p", got, oldest)
	}
	if got := p.shownAt(11); got != nil {
		t.Errorf("shown at frame 11 with no later command: %p, want nil (the body now)", got)
	}
}

// A shooter with no client (a bot, none) is tested on the body where it is now: it aims there, not at a record (review of #406:
// with the lag for every shooter, a bot's hitscan tested a walking human 2 ticks back, 0.18 m, and a dash dodged it).
func TestOnlyAClientsShotReadsABodyByItsShownLag(t *testing.T) {
	m := &Match{deps: &Deps{Settings: Settings{Body: bodyscript.NewSettings(func(string) string { return "" })}}}
	target := &Player{m: m, body: 7, hasBody: true, shownRing: []shownRecord{{frame: 10, body: 7}}}
	fresh := &Player{m: m, body: 6, hasBody: true} // a new body before its first command: shown as it is now
	human := &Player{m: m, body: 8, hasBody: true}
	bot := &Player{m: m, body: 9, hasBody: true, bot: &heroBot{}}
	m.players = []*Player{target, fresh, human, bot}
	if got := m.shownLag(human, 6); got != 0 {
		t.Errorf("a body with no kept record: lag %d, want 0", got)
	}
	for _, c := range []struct {
		name   string
		viewer combat.Combatant
		want   int
	}{
		{"a client's shot", human, m.shownDelay()},
		{"a bot's shot", bot, 0},
		{"no shooter", nil, 0},
	} {
		if got := m.shownLag(c.viewer, 7); got != c.want {
			t.Errorf("%s: lag %d, want %d", c.name, got, c.want)
		}
	}
}
