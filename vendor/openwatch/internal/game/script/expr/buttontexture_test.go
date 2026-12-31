// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/scripttest"
)

// buttonCtx is a class context that answers the button texture table from a graph store.
type buttonCtx struct {
	*classCtx
	store *graph.Store
}

func (c buttonCtx) ButtonTexture(button uint64) (uint64, bool) {
	r, ok := c.store.Record(guidname.DataCommWheel)
	if !ok {
		return 0, false
	}
	return r.ButtonTexture(button)
}

// Catches: STUConfigVarGetTextureForLogicalButton answering anything but the texture the generic settings 0x1A5 table
// gives the button, or a value other than Asset(0) for a button no row names. The data agrees with itself: the ping graph
// 0x686 n114/n119 sets PingTexture 004:7114 for button 096:16F, and the table's row for 0x0A9000000000016F names
// 0x0C00000000007114. Needs the install (the table is a record of the graph data, decoder 93).
func TestButtonTextureIsTheTablesRow(t *testing.T) {
	store := scripttest.Graphs(t)
	if _, ok := store.Record(guidname.DataCommWheel); !ok {
		t.Fatal("the graph data has no button texture table 0x0CA00000000001A5")
	}
	ctx := buttonCtx{newClassCtx(), store}
	texture := func(button string) expr.Value { // the data's form: the button as STUConfigVarInputLogicalButton (0x686 n114)
		return expr.Evaluate(expr.Config{"$": expr.ButtonTextureClass, "m_inputLogicalButton": expr.Config{"$": "STUConfigVarInputLogicalButton",
			"m_inputLogicalButton": button, "m_jitPtr": 0, "m_resourceKey": nil}}, ctx)
	}
	if v := texture("0x0A9000000000016F"); v != (expr.Asset{GUID: guidname.TextureVoiceUpPing}) {
		t.Errorf("button 096:16F gives %v, want asset 0x0C00000000007114", v)
	}
	if v := texture("0x0A90000000FFFFFF"); v != (expr.Asset{}) {
		t.Errorf("a button no row names gives %v, want asset 0", v)
	}
	if v := expr.Evaluate(expr.Config{"$": expr.ButtonTextureClass}, ctx); v != (expr.Asset{}) {
		t.Errorf("no button gives %v, want asset 0", v)
	}
}
