// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// imageCtx is a class context that holds one hero record's image table (expr.HeroImages).
type imageCtx struct {
	*classCtx
	hero   uint64
	images map[uint64]uint64
}

func (c imageCtx) HeroImage(hero, key uint64) (uint64, bool) {
	if hero != c.hero {
		return 0, false
	}
	return c.images[key], true
}

func assetVar(g string) map[string]any {
	return map[string]any{"$": "STUConfigVarUXDisplayText", "m_displayText": g}
}

// Catches: STUConfigVarGetHeroIcon answered unlike: m_useLargeIcon picks the image 0x0D800000000040C8, else the image keyed by
// m_portrait (0 when the table has no such key); no hero or a non-hero asset writes Asset(0); a hero the context does not hold
// is left to Native.
func TestHeroIconAsStock(t *testing.T) {
	t.Parallel()
	const tracer = "0x02E0000000000003"
	ctx := imageCtx{classCtx: newClassCtx(), hero: guidname.HeroTracer, images: map[uint64]uint64{
		guidname.IdentifierHeroImageIcon: guidname.TextureTracerIcon, guidname.IdentifierHeroImageLarge: guidname.TextureTracerImageLarge, guidname.IdentifierHeroImagePlayer: guidname.TextureTracerPlayerImage,
	}}
	yes := map[string]any{"$": "STUConfigVarBool", "m_value": true}
	for _, tc := range []struct {
		name string
		cfg  expr.Config
		want expr.Value
	}{
		{"large flag", expr.Config{"m_hero": assetVar(tracer), stuname.M_portrait: assetVar("0x0D800000000040C7"), stuname.M_useLargeIcon: yes}, expr.Asset{GUID: guidname.TextureTracerImageLarge}},
		{"keyed", expr.Config{"m_hero": assetVar(tracer), stuname.M_portrait: assetVar("0x0D800000000040C7")}, expr.Asset{GUID: guidname.TextureTracerIcon}},
		{"player key, table", expr.Config{"m_hero": assetVar(tracer), stuname.M_portrait: assetVar("0x0D800000000040C9")}, expr.Asset{GUID: guidname.TextureTracerPlayerImage}},
		{"missing key", expr.Config{"m_hero": assetVar(tracer), stuname.M_portrait: assetVar("0x0D80000000004FFF")}, expr.Asset{}},
		{"no key", expr.Config{"m_hero": assetVar(tracer)}, expr.Asset{}},
		{"no hero", expr.Config{stuname.M_useLargeIcon: yes}, expr.Asset{}},
		{"not a hero", expr.Config{"m_hero": assetVar("0x0400000000000001"), stuname.M_useLargeIcon: yes}, expr.Asset{}},
	} {
		tc.cfg["$"] = expr.HeroIconClass
		if got := expr.Evaluate(tc.cfg, ctx); got != tc.want {
			t.Errorf("%s: %#v, want %#v", tc.name, got, tc.want)
		}
	}
	// a hero the context does not hold, or a context with no image tables, is left to Native (no value from the class itself)
	unknown := expr.Config{"$": expr.HeroIconClass, "m_hero": assetVar("0x02E0000000000002"), stuname.M_useLargeIcon: yes}
	if got, ok := expr.Evaluate(unknown, ctx).(expr.Asset); ok && got.GUID != 0 {
		t.Errorf("unheld hero answered %#v", got)
	}
	for _, cfg := range instancesOf(t, expr.HeroIconClass) {
		expr.Evaluate(cfg, ctx) // every data instance evaluates without a panic
	}
}
