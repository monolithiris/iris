// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"maps"
	"math/rand/v2"
	"slices"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/guidname"
)

// The wave audit (docs/RETRIBUTION.md, "The wave audit").

// reachable are the spawners and spots the directors can bring at the mission, over many missions' draws.
func reachable(enc *archives.Encounter, m archives.Mission, missions int) (spawners map[int]bool, tags map[string]bool) {
	spawners, tags = map[int]bool{}, map[string]bool{}
	for seed := range missions {
		rng := rand.New(rand.NewPCG(uint64(seed), uint64(seed)))
		for _, d := range enc.Directors {
			ran := map[int]bool{}
			for _, i := range d.Steps(m, rng) {
				for i >= 0 {
					ran[i] = true
					e := d.Entries[i]
					for _, s := range e.Spawners {
						spawners[s] = true
					}
					for _, t := range e.Tags {
						tags[t.Tag] = true
					}
					next := e.Text(guidname.IdentifierNextEntry)
					if next == "" {
						break
					}
					i = d.Pick(next, m, ran, rng)
					if i >= 0 && ran[i] {
						break // a chain back to a finished entry
					}
				}
			}
		}
	}
	return spawners, tags
}

// Catches (the user, in several runs: "bots from airships and boats just don't spawn in sometimes"; "99% sure some waves are
// missing"): a step or chain naming an identifier always took the same entry of it, so of 2195's seven alternates (its 0x36B7 and
// 0x3652) the same two ran in every mission, and 1105's second 0x31ED never. No boat of the terrace ever came. DATA: which entries
// exist; INFERRED: the draw. Over missions every spawner an entry names, and every tag of a point group, is brought.
func TestARetributionEveryEntryOfTheDataCanRun(t *testing.T) {
	a, _ := retributionBench(t, guidname.CardRetributionStoryNormal)
	enc := a.m.deps.Encounter
	spawners, tags := reachable(enc, archives.Mission{Difficulty: archives.Legendary}, 200)
	for _, d := range enc.Directors {
		for _, e := range d.Entries {
			if e.Rule != nil && slices.Contains(e.Rule.Flags, archives.FlagAllHeroes) {
				continue // the All Heroes rule's, not the story's
			}
			if e.Rule != nil && e.Rule.Max > 0 && e.Rule.Max < archives.Legendary {
				continue // ran at the difficulties under Legendary (035A5's first)
			}
			for _, s := range e.Spawners {
				if !spawners[s] {
					t.Errorf("director %d: spawner %d of entry %s never comes", d.Index, s, e.ID)
				}
			}
			for _, x := range e.Tags {
				if !tags[x.Tag] {
					t.Errorf("director %d: tag %s of entry %s never comes", d.Index, x.Tag, e.ID)
				}
			}
		}
	}
}

// Catches: a draw that takes an entry twice in a mission, or ignores the data's weight (1422's All Heroes 0x3242 at spawner 574 has
// m_fightWeight 0.5, its two others 1).
func TestARetributionADrawTakesAnEntryOnceAndByItsWeight(t *testing.T) {
	a, _ := retributionBench(t, guidname.CardRetributionStoryNormal)
	enc := a.m.deps.Encounter
	var terrace, street archives.Director
	for _, d := range enc.Directors {
		switch d.Index {
		case 2195:
			terrace = d
		case 1422:
			street = d
		}
	}
	story := archives.Mission{Difficulty: archives.Normal}
	const chain = "0x0D800000000036B7"
	for seed := range 100 {
		steps := terrace.Steps(story, rand.New(rand.NewPCG(uint64(seed), 7)))
		seen := map[int]bool{}
		for _, i := range steps {
			if seen[i] {
				t.Fatalf("seed %d: entry %d twice in %v", seed, i, steps)
			}
			seen[i] = true
		}
	}
	all := archives.Mission{Difficulty: archives.Expert, AllHeroes: true}
	counts := map[int]int{}
	rng := rand.New(rand.NewPCG(3, 3))
	for range 3000 {
		counts[street.Pick("0x0D80000000003242", all, map[int]bool{}, rng)]++
	}
	light, heavy := counts[3], counts[2]
	if light == 0 || float64(light)/float64(heavy) > 0.65 || float64(light)/float64(heavy) < 0.35 {
		t.Fatalf("0x3242's draws %v: the entry of weight 0.5 came %d times to %d", counts, light, heavy)
	}
	if terrace.Pick(chain, story, map[int]bool{}, nil) != 7 {
		t.Fatal("no draw: the first entry of the identifier")
	}
}

// Catches: a spawner of the map that no entry names and no director takes (DATA: 13 of 39 are named nowhere).
func TestARetributionEverySpawnerFallsToADirector(t *testing.T) {
	a, _ := retributionBench(t, guidname.CardRetributionStoryNormal)
	enc := a.m.deps.Encounter
	spawners, _ := reachable(enc, archives.Mission{Difficulty: archives.Legendary}, 200)
	allHeroes, _ := reachable(enc, archives.Mission{Difficulty: archives.Legendary, AllHeroes: true}, 200) // 1606's 493 and 1458: DATA
	maps.Copy(spawners, allHeroes)
	for _, d := range enc.Directors {
		for _, s := range enc.Reserve(&d) {
			spawners[s.Index] = true
		}
	}
	for _, s := range enc.Spawners {
		if !spawners[s.Index] {
			t.Errorf("spawner %d at %v is neither named nor taken", s.Index, s.At)
		}
	}
}
