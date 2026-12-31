// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

func TestJunkensteinPrefersTheAuthoredCardDifficulty(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"gameRulesets":{"cardDifficulty":{
		"0x063000000000003C": "0x0D80000000001960",
		"0x063000000000ABCD": "0x0D8000000000195F"
	}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for card, want := range map[uint64]uint64{
		0x3C:   guidname.IdentifierDifficultyLegendary,
		0x3D:   0,
		0xABCD: guidname.IdentifierDifficultyHard,
		0xABCE: 0,
	} {
		m := &Match{
			deps: &Deps{Graphs: store}, maps: catalogMap{ModeGUID: guidname.ModeJunkensteinsRevenge},
			card: guidname.TypeCard | card,
		}
		if got, known := (modeFacts{m}).ModeDifficulty(); got != want || known != (want != 0) {
			t.Errorf("card %X: difficulty %X, known %t, want %X", card, got, known, want)
		}
	}
	old, err := graph.Parse([]byte(`{"gameRulesets":{"cards":{}}}`))
	if err != nil {
		t.Fatal(err)
	}
	m := &Match{
		deps: &Deps{Graphs: old}, maps: catalogMap{ModeGUID: guidname.ModeJunkensteinsRevenge},
		card: guidname.TypeCard | 0x3D,
	}
	if got, known := (modeFacts{m}).ModeDifficulty(); !known || got != guidname.IdentifierDifficultyHard {
		t.Errorf("legacy hard card: difficulty %X, known %t", got, known)
	}
}

func TestJunkensteinUsesTheQueueCardDifficulty(t *testing.T) {
	const endlessMode = guidname.TypeMode | 0x2A
	difficulties := [...]uint64{
		guidname.IdentifierDifficultyNormal,
		guidname.IdentifierDifficultyHard,
		guidname.IdentifierDifficultyExpert,
		guidname.IdentifierDifficultyLegendary,
	}
	for _, variant := range []struct {
		mode    uint64
		cards   []uint64
		indices []int
	}{
		{guidname.ModeJunkensteinsRevenge, []uint64{0x3C, 0x3D, 0x4A, 0x3E}, []int{0, 1, 2, 3}},
		{endlessMode, []uint64{0x43, 0x44, 0x49, 0x45}, []int{0, 1, 2, 3}},
		{guidname.ModeJunkensteinsRevenge, []uint64{0x16B, 0x16C, 0x16D, 0x16E, 0x16F, 0x170}, []int{2, 2, 2, 2, 2, 2}},
	} {
		game, ok := testDeps(t).Maps.Find(guidname.MapJunkensteinsRevenge, variant.mode, "Junkenstein's Revenge", false, []int{4})
		if !ok {
			t.Fatalf("no host for Junkenstein mode %X", variant.mode)
		}
		for i, card := range variant.cards {
			t.Run(fmt.Sprintf("card-%X", card), func(t *testing.T) {
				a := newBenchCard(t, game, guidname.TypeCard|card, serverOnly(nil))
				r := a.m.modePlay.mode
				if r == nil || r.Graph != 0xC8C {
					t.Fatal("Junkenstein mode graph 0xC8C failed to start")
				}
				a.step()
				want := variant.indices[i]
				// C8C n263 reads the card and n149 selects the difficulty index used by the waves.
				if got := r.EntityVar(GameModeEntity, 6751); got != (expr.Asset{GUID: difficulties[want]}) {
					t.Errorf("the mode difficulty identifier is %v, want %X", got, difficulties[want])
				}
				if got := expr.ToInt(r.EntityVar(GameModeEntity, 9948), -1); got != want {
					t.Errorf("the mode difficulty index is %d, want %d", got, want)
				}
			})
		}
	}
}
