// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/guidname"
)

// startLog keeps the match's warnings.
type startLog struct {
	mu    sync.Mutex
	warns []string
}

func (l *startLog) Infof(string, ...any) {}
func (l *startLog) Warnf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.warns = append(l.warns, fmt.Sprintf(format, args...))
}

// A panic in the making of the mode's runner leaves the match made, without its mode graph, as a graph the data lacks does: it
// used to take the lobby down with the match. After commit 0a4130e5 (objectfault_test.go
// TestAPanicAtTheStartOfAnObjectOrOfTheModeLeavesTheMatchMade, its mode half), the start made to panic by a match with no
// version tables, then a player who joins and picks.
func TestAPanicAtTheStartOfTheModeLeavesTheMatchMade(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	log := &startLog{}
	a := newBenchWith(t, game, func(d *Deps) { d.Log = log })
	if a.m.modePlay.mode == nil {
		t.Fatal("no mode graph to begin with")
	}
	names := a.m.deps.Names
	a.m.deps.Names, a.m.modePlay.mode = nil, nil
	a.m.startMode()
	a.m.deps.Names = names
	if a.m.modePlay.mode != nil {
		t.Fatal("a mode graph whose start panicked is there")
	}
	found := false
	for _, w := range log.warns {
		found = found || strings.Contains(w, "its start failed")
	}
	if !found {
		t.Fatalf("no warning of the failed start: %q", log.warns)
	}
	p := a.join(1, "blue", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	a.run(2)
}
