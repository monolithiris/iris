// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// Catches: the player's saved settings (profile 22204 entries, gamehost.PlayerSpec.Settings) not reaching the body's
// control variables, and a 21623 in the match not changing them. Mercy's "Guardian Angel Prefers Beam Target"
// (0x0D80000000001E48, default true) is the variable Guardian Angel's graph 0x6E n104 reads (owner 0x1E48) to take the
// beam target. Key 0x00E01E48: group index 0xE0 | identifier 0x1E48.
func TestMercysBodyTakesTheSavedGuardianAngelSetting(t *testing.T) {
	t.Parallel()
	const mercy, key = guidname.HeroMercy, 0x00E01E48
	control := func(settings map[uint32]uint64) (*bench, *Player) {
		a := newBenchWith(t, practice([2]int{1, 0}), nil)
		p := a.add(gamehost.PlayerSpec{Account: 1, Name: "blue", Settings: settings})
		box := &testBox{clock: &a.tick, stock: stockChecker(a.t, a.m.deps.Graphs), mapGUID: a.m.maps.MapGUID, t: a.t}
		p.Attach(box)
		a.boxes[p] = box
		a.spawn(p)
		a.pick(p, mercy)
		for i := 0; i < 30*62 && (!p.hasBody || p.hero.GUID != mercy || p.bodyScript == nil); i++ {
			a.step()
		}
		if !p.hasBody || p.bodyScript == nil {
			t.Fatalf("no Mercy body")
		}
		return a, p
	}
	value := func(p *Player) expr.Value {
		v := p.bodyScript.Comp.EntityVar(0x1E48, false)
		if v == nil {
			return nil
		}
		return v.Value()
	}
	_, plain := control(nil)
	if got := value(plain); got != true {
		t.Fatalf("no saved setting: 0x1E48 = %v, want the default true", got)
	}
	a, saved := control(map[uint32]uint64{key: 0, 0xE07F6F: 238})
	if got := value(saved); got != false {
		t.Fatalf("saved off: 0x1E48 = %v, want false", got)
	}
	a.m.ChangeSetting(saved, jamcodec.Message{"+0x78": uint64(1), "+0x80": uint32(key)})
	if got := value(saved); got != true {
		t.Fatalf("after 21623 on: 0x1E48 = %v, want true", got)
	}
	if saved.settings[key] != 1 {
		t.Fatalf("the player kept %v for later bodies, want 1", saved.settings[key])
	}
}
