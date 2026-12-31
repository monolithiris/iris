// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stockcheck

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
)

// kr2's crash card (0C7:1B4, Competitive Season 32 Open Queue) and Quick Play role queue's (0C7:ED).
const kr2Card, qpCard = guidname.CardCompetitiveSeason32OpenQueue, guidname.CardQuickPlay

func TestAnAssetOnlyUnloadedPackagesLoadIsNotResident(t *testing.T) {
	t.Parallel()
	const hero, mapAsset = guidname.HeroReaper, 0x0BB0000000000010
	res := NewResidency(map[uint64][]uint64{
		kr2Card:  {guidname.PackageQueueCards},
		hero:     {guidname.PackageQueueCards, 0x0740000000000002}, // also a hero package: held
		mapAsset: nil,                                              // no package: not judged
	})
	for _, c := range []struct {
		ctx  Context
		guid uint64
		want bool
	}{{Match, kr2Card, false}, {FrontEnd, kr2Card, true}, {Match, hero, true}, {Match, mapAsset, true}, {Match, 0x0BB0000000000099, true}} {
		if got, why := res.Resident(State{Context: c.ctx}, c.guid); got != c.want {
			t.Errorf("Resident(%v, %#x) = %v (%s), want %v", c.ctx, c.guid, got, why, c.want)
		}
	}
	r := NewRefs(func(uint64) bool { return true })
	r.Residency, r.Context = res, Match
	r.Components("mode entity", map[int]map[int]any{114: {2: uint64(kr2Card)}})
	if len(r.Violations) != 1 || r.Violations[0].Type != "not_resident" {
		t.Fatalf("violations %v, want one not_resident", r.Violations)
	}
}

// Catches: the reference rule refusing component 114 field 2 when it names the ruleset the game setup carries,
// or passing it unchecked otherwise. Story rulesets are loaded only by the front-end queue card package (released in a match).
// Equal to the setup's ruleset: accepted; before any setup, another ruleset or a queue card: refused as not resident; a ruleset
// the install lacks: refused even when equal.
func TestTheModesRulesetIsHeldToResidencyOnlyWhenItDiffersFromTheSetups(t *testing.T) {
	t.Parallel()
	const story, other, missing = guidname.RulesetUprisingStory, guidname.RulesetStory, 0x0FD0000000000F00
	res := NewResidency(map[uint64][]uint64{story: {guidname.PackageQueueCards}, other: {guidname.PackageQueueCards}, kr2Card: {guidname.PackageQueueCards}})
	setup := func(ruleset uint64) jamcodec.Message {
		return jamcodec.Message{"+0x0": jamcodec.Message{"+0x0": jamcodec.Message{"+0xA8": ruleset, "+0xB0": uint64(guidname.ModeUprising)}}}
	}
	for _, c := range []struct {
		name       string
		setup      jamcodec.Message
		components map[int]map[int]any
		want       string // the one violation's type, "" for none
	}{
		{"field 2 the setup's ruleset", setup(story), map[int]map[int]any{114: {1: uint64(guidname.ModeUprising), 2: uint64(story)}}, ""},
		{"field 2 a ruleset before any setup", nil, map[int]map[int]any{114: {2: uint64(story)}}, "not_resident"},
		{"field 2 another ruleset than the setup's", setup(story), map[int]map[int]any{114: {2: uint64(other)}}, "not_resident"},
		{"field 2 a queue card", setup(story), map[int]map[int]any{114: {2: uint64(kr2Card)}}, "not_resident"},
		{"field 2 a ruleset the install lacks", setup(missing), map[int]map[int]any{114: {2: uint64(missing)}}, "asset"},
	} {
		r := NewRefs(func(g uint64) bool { return g != missing })
		r.Residency, r.Context = res, Match
		r.GameStruct(c.setup)
		r.Components("mode entity", c.components)
		switch {
		case c.want == "" && len(r.Violations) != 0:
			t.Errorf("%s: violations %v, want none", c.name, r.Violations)
		case c.want != "" && (len(r.Violations) != 1 || r.Violations[0].Type != c.want):
			t.Errorf("%s: violations %v, want one %s", c.name, r.Violations, c.want)
		}
	}
}

func TestAMatchHoldsOnlyItsModeAndTheKeptUIPackagesAndReportsUnpickedHeroAssets(t *testing.T) {
	t.Parallel()
	const escort, elim = guidname.ModeEscort, guidname.ModeHybrid
	const escortAsset, elimAsset, keptUI, tracer, genji, tracerFX = 0x0BB0000000000001, 0x0BB0000000000002, 0x0BB0000000000003, guidname.HeroTracer, guidname.HeroGenji, 0x0BB0000000000004
	res := NewResidency(map[uint64][]uint64{
		escortAsset: {escort}, elimAsset: {elim}, keptUI: {guidname.PackageQueueCards, guidname.PackageUI29}, tracerFX: {tracer},
	})
	r := NewRefs(func(uint64) bool { return true })
	r.Residency, r.Context = res, Match
	r.Components("mode entity", map[int]map[int]any{114: {1: uint64(escort)}})
	r.Components("player", map[int]map[int]any{75: {0: uint64(genji)}})
	r.Asset("var a", "t", escortAsset)
	r.Asset("var b", "t", keptUI)
	r.Asset("var c", "t", tracerFX)
	if len(r.Violations) != 0 || len(r.HeroOnly) != 1 {
		t.Fatalf("violations %v, hero-only %v; want none and one (Tracer's asset, Genji picked)", r.Violations, r.HeroOnly)
	}
	r.Components("player", map[int]map[int]any{75: {0: uint64(tracer)}})
	r.Asset("var c", "t", tracerFX)
	r.Asset("var d", "t", elimAsset) // another mode's package
	if len(r.Violations) != 1 || r.Violations[0].Type != "not_resident" || len(r.HeroOnly) != 1 {
		t.Fatalf("violations %v, hero-only %v; want one not_resident (Elimination's asset) and no new hero-only", r.Violations, r.HeroOnly)
	}
}
