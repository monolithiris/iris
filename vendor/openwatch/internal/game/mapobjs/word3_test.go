// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"testing"

	"openwatch/internal/game/query"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// word3World is a query world of a flag (team 0) and three candidates: a hero of each team and a team-1 entity of no hero kind.
type word3World struct{ facts map[uint32]query.Facts }

func (w word3World) Facts(entity uint32) (query.Facts, bool) { f, ok := w.facts[entity]; return f, ok }
func (w word3World) OwnerEntity(entity uint32) uint32        { return entity }
func (w word3World) FreeForAll() bool                        { return false }
func (w word3World) Candidates() []query.Facts               { return nil }
func (w word3World) Clear(query.SightRay) bool               { return true }

type word3Host struct {
	Host
	w word3World
}

func (h word3Host) Query() query.World { return h.w }

// Catches (p110_word3): a map object's TrackTargets (nodes.pawnTargets) tested the bodies' flags against m_requiresBitmask as one-of and
// the relation against its graph's team, never the kinds (m_acceptBitmask) on the candidate's word; the client's filter test
// runs for the object as for any entity (query.Masks: the kinds, Entity_IsHostile of the two parties). Capture the Flag's touch
// search (kinds 0x40000, enemies: 0xCDE n6) so takes only the other team's players.
func TestAMapObjectsSearchIsTheClientsMaskTest(t *testing.T) {
	t.Parallel()
	const flag, ally, foe, foePet = 0x9000, 0x100, 0x200, 0x300
	const team0, team1, player = 0x800000, 0x1000000, 0x40000
	w := &world{r: &Runner{host: word3Host{w: word3World{facts: map[uint32]query.Facts{
		flag:   {Entity: flag, Team: 0, Word: team0, WordKnown: true},
		ally:   {Entity: ally, Team: 0, Word: team0 | player | 1, Hero: true},
		foe:    {Entity: foe, Team: 1, Word: team1 | player | 1, Hero: true},
		foePet: {Entity: foePet, Team: 1, Word: team1, WordKnown: true},
	}}}}}
	filter := data.Object{"$": "STUConfigVarFilter", stuname.M_acceptBitmask: float64(player), stuname.M_requiresRelativeBitmask: float64(2)}
	for _, c := range []struct {
		candidate uint32
		pass      bool
	}{{ally, false}, {foe, true}, {foePet, false}} {
		pass, settled := w.PassesMasksOf(filter, flag, c.candidate)
		if !settled || pass != c.pass {
			t.Errorf("%#x: pass %v settled %v, want pass %v", c.candidate, pass, settled, c.pass)
		}
		// a list reads the filter's masks once and hands them in (runtime.MaskReader): the same answer
		masks, _ := runtime.FilterMasks(filter)
		if readPass, readSettled := w.PassesReadMasksOf(filter, masks, flag, c.candidate); readPass != pass || readSettled != settled {
			t.Errorf("%#x: read masks pass %v settled %v, want %v %v", c.candidate, readPass, readSettled, pass, settled)
		}
	}
	if _, settled := w.PassesMasksOf(filter, 0x9999, foe); settled {
		t.Errorf("an asker the query world does not know: settled, want the words-only reading")
	}
}
