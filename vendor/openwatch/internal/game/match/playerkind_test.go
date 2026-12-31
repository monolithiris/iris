// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/query"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

// The kind 0x40000 of the entity filters (m_acceptBitmask) is the kind of a body a player controls (gap-sv4): the searches of Echo's
// Duplicate (graph 0x19EB n27), Sombra's detection (0xC9B n128) and the graph 0x2535 nine heroes share (n70) all take it, with the
// filter's relations (an enemy only: m_rejectRelativeBitmask 5 leaves out allies and the asker). With the bodies carrying BodyKind alone none of
// them found anyone; with PlayerKind in the word of a player's body each finds the enemy hero ahead and neither the ally beside
// it nor the asker. The searches run from three different heroes' bodies, so the rule is the word's and no hero's.
var kindSearches = []struct {
	name       string
	graph, pos int
}{{"echo duplicate", 0x19EB, 27}, {"sombra detection", 0xC9B, 128}, {"shared 0x2535", 0x2535, 70}}

// heroGUID is the GUID of the hero of that name in the tables.
func heroGUID(t *testing.T, deps *Deps, name string) uint64 {
	t.Helper()
	for _, h := range deps.Heroes.All() {
		if h.Name == name {
			return h.GUID
		}
	}
	t.Fatalf("no hero %q", name)
	return 0
}

func TestAPlayerKindSearchFindsTheEnemyHeroAheadAndNeitherAllyNorSelf(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	for _, name := range []string{"Echo", "Sombra", "Reaper"} {
		hero := heroGUID(t, deps, name)
		s := newSceneTuned(t, [2]int{2, 1}, nil, sceneHero{"Alpha", hero, 0}, sceneHero{"Ally", tankHero, 0}, sceneHero{"Enemy", tankHero, 1})
		a, ally, enemy := s.order[0], s.order[1], s.order[2]
		s.placeFrom(a, a, [3]float64{0, 0, 30})
		s.placeFrom(ally, a, [3]float64{4, 0, 6})
		s.placeFrom(enemy, a, [3]float64{0, 0, 10})
		s.drive(0.2, actor{a, steady(input{})}, actor{ally, steady(input{})}, actor{enemy, steady(input{})})
		instances := a.bodyScript.Comp.Instances()
		if len(instances) == 0 {
			t.Fatalf("%s: the body runs no graph", name)
		}
		w := searchWorld{s.a.m}
		for _, search := range kindSearches {
			node := deps.Graphs.Graph(search.graph).Node(search.pos)
			fields := data.Object{}
			for k, v := range node.Fields {
				fields[k] = v
			}
			// the filter alone is asked: every body within 40 m, no cone, no sight line
			fields[stuname.M_coneWidthInDegrees], fields[stuname.M_lineOfSightRequired], fields["m_radius"] = nil, false, float64(40)
			found := query.Search(w, fields, query.InstanceAsker(w, instances[0]))
			if !slices.Contains(found, enemy.body) {
				t.Errorf("%s, %s: the enemy hero ahead is not found (found %v)", name, search.name, found)
			}
			if slices.Contains(found, ally.body) || slices.Contains(found, a.body) {
				t.Errorf("%s, %s: the ally or the asker is found (found %v)", name, search.name, found)
			}
		}
	}
}

// A player's body carries the kind in the word the clients receive, and a training bot's does not (its word is BodyKind and the team).
func TestAPlayersBodyCarriesTheKindTheFiltersNameAndABotDoesNot(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
	for _, p := range s.order {
		for name, components := range map[string][]uint64{"own": word26(s.a.m.ownComponents(p)), "remote": word26(s.a.m.bodyComponents(p, p.teamBits()))} {
			if len(components) != 1 || components[0]&PlayerKind == 0 || components[0]&BodyKind != BodyKind {
				t.Errorf("%s body word %#x, want the team bit, BodyKind and PlayerKind", name, components)
			}
		}
	}
	if BodyKind&PlayerKind != 0 {
		t.Errorf("BodyKind %#x already holds PlayerKind: a bot would carry it", BodyKind)
	}
}

// word26 are the filter words (component 26) of a set of components.
func word26(components world.Components) []uint64 {
	var out []uint64
	for _, c := range components {
		if c.Index == 26 {
			out = append(out, c.Values[0].(uint64))
		}
	}
	return out
}
