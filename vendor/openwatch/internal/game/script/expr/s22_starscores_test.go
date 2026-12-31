// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"reflect"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/scripttest"
)

// starCtx is a class context in a match of one mode that answers the star score table from a graph store.
type starCtx struct {
	*classCtx
	store *graph.Store
	mode  uint64
}

func (c starCtx) StarScores(difficulty uint64) ([]float64, bool) {
	r, ok := c.store.Record(guidname.DataPVEScoring)
	if !ok {
		return nil, false
	}
	return r.StarScores(c.mode, difficulty)
}

// Catches: STUConfigVarGetCurrentGameModeScoreArray answering anything but the generic settings 0x13B row of the match's
// mode: the scores below the count the difficulty's entry gives, -1 from it on, every score for a difficulty no entry
// names, an empty list for a mode no row names. Mode 023:F's row: scores 2500 5000 10000 15000 20000,
// difficulty 0D8:195E keeps 3, 0D8:195F keeps 4. Needs the install (the table is a record of the graph data, decoder 94).
func TestStarScoresAreTheModesRowAtTheDifficulty(t *testing.T) {
	store := scripttest.Graphs(t)
	if _, ok := store.Record(guidname.DataPVEScoring); !ok {
		t.Fatal("the graph data has no star score table 0x0CA000000000013B")
	}
	scores := func(mode uint64, difficulty string) expr.Value {
		cfg := expr.Config{"$": expr.StarScoresClass}
		if difficulty != "" {
			cfg["m_difficulty"] = expr.Config{"$": "STUConfigVarInputLogicalButton", "m_inputLogicalButton": difficulty, "m_jitPtr": 0, "m_resourceKey": nil}
		}
		return expr.Evaluate(cfg, starCtx{newClassCtx(), store, mode})
	}
	cases := []struct {
		mode       uint64
		difficulty string
		want       expr.Array
	}{
		{guidname.ModeUprising, "0x0D8000000000195E", expr.Array{2500.0, 5000.0, 10000.0, -1.0, -1.0}},
		{guidname.ModeUprising, "0x0D8000000000195F", expr.Array{2500.0, 5000.0, 10000.0, 15000.0, -1.0}},
		{guidname.ModeUprising, "0x0D80000000FFFFFF", expr.Array{2500.0, 5000.0, 10000.0, 15000.0, 20000.0}},
		{0x0230000000FFFFFF, "0x0D8000000000195E", expr.Array{}},
	}
	for _, c := range cases {
		if got := scores(c.mode, c.difficulty); !reflect.DeepEqual(got, c.want) {
			t.Errorf("mode %X difficulty %s: %#v, want %#v", c.mode, c.difficulty, got, c.want)
		}
	}
}
