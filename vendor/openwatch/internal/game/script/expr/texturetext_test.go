// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
)

// Catches: STUConfigVarStringTexture printing anything but "<tx%16llx>" of its texture's GUID
// , or a value where it has no texture (the empty string). The data's one
// instance (graph 0x1B4A, the Workshop value table) names m_texture.
func TestTextureTextIsTheIconString(t *testing.T) {
	text := func(texture any) expr.Value {
		cfg := expr.Config{"$": expr.TextureTextClass}
		if texture != nil {
			cfg["m_texture"] = texture
		}
		return expr.Evaluate(cfg, newClassCtx())
	}
	if v := text(expr.Config{"$": "STUConfigVarTexture", "m_resourceKey": "0x0000000000000000", "m_texture": "0x00C0000000001A2B"}); v != "<tx  c0000000001a2b>" {
		t.Errorf("a texture prints %q, want %q (space padded to 16)", v, "<tx  c0000000001a2b>")
	}
	if v := text(nil); v != "" {
		t.Errorf("no texture prints %q, want the empty string", v)
	}
	store := scripttest.Graphs(t)
	seen := 0
	for _, idx := range store.Indexes() {
		g := store.Graph(idx)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil {
				continue
			}
			walkConfigs(map[string]any(n.Fields), func(o map[string]any) {
				if o["$"] != expr.TextureTextClass {
					return
				}
				seen++
				if _, ok := o["m_texture"]; !ok {
					t.Fatalf("graph %X: STUConfigVarStringTexture without m_texture: %v", idx, o)
				}
			})
		}
	}
	if seen == 0 {
		t.Fatal("no graph uses STUConfigVarStringTexture (graph 0x1B4A holds one)")
	}
}
