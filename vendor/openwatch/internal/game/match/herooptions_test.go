// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroptions"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/jamcodec"
	"openwatch/internal/testutil"
)

func heroOptionEntry(hero, id, value uint64) jamcodec.Message {
	return jamcodec.Message{"+0x0": hero, "+0x8": id, "+0x10": value}
}

func TestHeroOptionsReplaceTheLastCompleteList(t *testing.T) {
	t.Parallel()
	table, err := heroptions.Load(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	m := &Match{deps: &Deps{HeroOptions: table, Log: quiet{}}}
	p := &Player{m: m}
	const lucio = guidname.HeroLucio
	m.HeroOptions(p, jamcodec.Message{"+0x78": []any{
		heroOptionEntry(lucio, guidname.IdentifierLucioWallJumpOnRelease, 0),
		heroOptionEntry(lucio, guidname.IdentifierLucioHoldForCrossfade, 1),
		heroOptionEntry(lucio, guidname.IdentifierLucioBackwardsWallRide, 1),
		heroOptionEntry(0, guidname.IdentifierLucioBackwardsWallRide, 1),
	}, "+0x90": true, "+0x91": false})
	if len(p.heroOptions) != 0 {
		t.Fatal("the first group took effect before the last")
	}
	m.HeroOptions(p, jamcodec.Message{"+0x78": []any{
		heroOptionEntry(0, 0x0D80000000002090, 0x0D80000000002092),
	}, "+0x90": false, "+0x91": true})
	got := p.heroOptions[lucio]
	if p.heroOptions.count() != 4 || len(got) != 3 || got[32856] != 0 || got[7766] != 1 || got[9473] != 1 || p.heroOptions[0][8336] != 0x0D80000000002092 {
		t.Fatalf("options = %v, want Lúcio's three options and only Allied Health Bars for all heroes", p.heroOptions)
	}
	m.HeroOptions(p, jamcodec.Message{"+0x78": []any{}, "+0x90": true, "+0x91": true})
	if len(p.heroOptions) != 0 {
		t.Fatalf("an empty list gave %v", p.heroOptions)
	}
}

// Catches: Allied Health Bars and Show Friendly Outlines doing nothing. The client sends them in 21604 with hero 0 (live
// recordings: #8336 0x0D80000000002092 "Always", #27568 0x0D80000000006BAF "Always"), and the server dropped every hero 0
// entry, so the body never held them: graph 0x1CF n164/n166 compare #8336 on the hero body with the choices "Off" and
// "Always", and the client's graph 0x2206 n32 switches on #27568 of the local player's view. Sent before the pick, they are
// on the body once it spawns; sent back to "Default", Allied Health Bars holds no value and the outlines their default.
func TestCommonHeroOptionsReachTheBody(t *testing.T) {
	t.Parallel()
	const healthBars, outlines = 8336, 27568
	const always, outlinesAlways, outlinesDefault = 0x0D80000000002092, 0x0D80000000006BAF, 0x0D80000000006BAC
	game := practice([2]int{1, 0})
	a := newBenchWith(t, game, nil)
	p := a.join(1, "A", 0)
	a.m.HeroOptions(p, jamcodec.Message{"+0x78": []any{
		heroOptionEntry(0, 0x0D80000000000000|healthBars, always),
		heroOptionEntry(0, 0x0D80000000000000|outlines, outlinesAlways),
	}, "+0x90": true, "+0x91": true})
	a.spawn(p)
	a.pick(p, strikeHero)
	a.run(1)
	if p.bodyScript == nil {
		t.Fatal("no body")
	}
	read := func(id int) expr.Value {
		if v := p.bodyScript.Comp.EntityVar(id, false); v != nil {
			return v.Value()
		}
		return nil
	}
	if read(healthBars) != (expr.Asset{GUID: always}) || read(outlines) != (expr.Asset{GUID: outlinesAlways}) {
		t.Fatalf("after the pick #%d = %v, #%d = %v, want both Always", healthBars, read(healthBars), outlines, read(outlines))
	}
	a.m.HeroOptions(p, jamcodec.Message{"+0x78": []any{}, "+0x90": true, "+0x91": true})
	if read(healthBars) != nil || read(outlines) != (expr.Asset{GUID: outlinesDefault}) {
		t.Fatalf("back to Default #%d = %v, #%d = %v", healthBars, read(healthBars), outlines, read(outlines))
	}
}
