// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/driver"
)

// Catches: the death camera's target steps (STUConfigVarGetGameModeParticipantBodyNext / STUConfigVarGetGameModeParticipantBodyPrev, 0x1CB) walking the one-shot search's set, which
// leaves a dead body out. The stock walk takes each entity's component 44 control slot and
// tests no death, so a killed player still gives its body.
func TestTheEntityStepsReachADeadPlayersBody(t *testing.T) {
	t.Parallel()
	hero := botHeroes[0]
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	p, q := a.join(1, "blue", 0), a.join(2, "red", 1)
	a.spawn(p)
	a.spawn(q)
	a.pick(p, hero)
	a.pick(q, hero)
	for i := 0; i < 30*62 && !(p.hasBody && q.hasBody && p.hero.GUID == hero); i++ {
		a.step()
	}
	if !p.hasBody {
		t.Fatalf("%X: no body", hero)
	}
	a.run(1)
	if !a.m.combat.Kill(p, q) {
		t.Fatalf("%X: the kill did not kill", hero)
	}
	if slices.Contains(a.m.searchableEntities(), p.body) {
		t.Fatalf("the one-shot search lists the dead body; the test no longer separates the walks")
	}
	walk := a.m.listControlled(nil, nil)
	if !slices.Contains(walk, driver.Controlled{Player: p.entity, Body: a.m.controlledOf(p)}) || a.m.controlledOf(p) != p.body {
		t.Errorf("walk %v: want the dead player %X with its body %X", walk, p.entity, p.body)
	}
	if !slices.Contains(walk, driver.Controlled{Player: q.entity, Body: q.body}) {
		t.Errorf("walk %v: want the living player %X with its body %X", walk, q.entity, q.body)
	}
}
