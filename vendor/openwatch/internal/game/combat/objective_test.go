// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/stats"
)

// objectiveKills is a stat source with event 46's Objective Kills counter 0x...31C (MEASURED, tools/statdump).
type objectiveKills struct{}

const objectiveKillsStat uint64 = 0x086000000000031C

func (objectiveKills) StatsOf(event int) []uint64 {
	if event == stats.EventObjectiveKill {
		return []uint64{objectiveKillsStat}
	}
	return nil
}

func (objectiveKills) StatKind(stat uint64) (update, frame int, ok bool) {
	return 0, 3, stat == objectiveKillsStat
}

// An elimination credit is an Objective Kill when the credited player or the victim is on an objective at the tick (the rule
// of Capture the Flag's 0x0DAA pos 5 to 8, with being on the point or by the payload for holding the flag), the killer's
// against a bot by the killer's place alone; off the objective it is none. Catches: Objective Kills never counted outside
// Capture the Flag, whose graph is the only one that raises 46.
func TestAnEliminationOnTheObjectiveIsAnObjectiveKill(t *testing.T) {
	t.Parallel()
	table := stats.NewTable(objectiveKills{})
	newPlayer := func(slot int, body uint32) *told {
		p := newTold(slot, body)
		p.record = stats.NewRecordOf(table)
		return p
	}
	killer, helper, victim := newPlayer(0, 0x101), newPlayer(1, 0x102), newPlayer(2, 0x203)
	victim.record.ObjectiveTime(100, 0.016)
	c := &Combat{tick: 101}
	c.creditOthers(&Vitals{attacks: []Attack{{By: helper, Amount: 50}}}, killer, victim, victim.body, victim.body)
	if got := helper.record.Value(objectiveKillsStat); got != 1 {
		t.Errorf("a credit for a victim on the point: %v objective kills, want 1", got)
	}
	c.tick = 200
	c.creditOthers(&Vitals{attacks: []Attack{{By: helper, Amount: 50}}}, killer, victim, victim.body, victim.body)
	if got := helper.record.Value(objectiveKillsStat); got != 1 {
		t.Errorf("a credit off the objective counted: %v objective kills, want 1", got)
	}
	c.objectiveKill(killer, nil)
	killer.record.ObjectiveTime(200, 0.016)
	c.objectiveKill(killer, nil)
	if got := killer.record.Value(objectiveKillsStat); got != 1 {
		t.Errorf("a bot killed off and then on the point: %v objective kills, want 1", got)
	}
}
