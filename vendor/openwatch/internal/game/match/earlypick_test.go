// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: a hero picked before the player's controller exists or has reached the pick (the client sends its pick as soon as
// the screen shows, even in the loading seconds) being dropped, so that the body made is another hero than the one picked.
// Ilios in Control with the graph's controller, a pick before the map is loaded and a pick the tick after.
func TestAHeroPickedBeforeTheControllerRunsIsTheHeroTheBodyComesAs(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	for _, m := range []struct {
		name     string
		mapGUID  uint64
		modeGUID uint64
	}{{"Ilios Control", guidname.MapIlios, guidname.ModeControl}, {"Gibraltar Escort", guidname.MapWatchpointGibraltar, guidname.ModeEscort}} {
		game, ok := deps.Maps.Find(m.mapGUID, m.modeGUID, m.name, false, []int{1, 1})
		if !ok {
			t.Logf("%s is not in the map list", m.name)
			continue
		}
		for _, c := range []struct {
			name  string
			early int // 0: before the map is loaded; 1: right after it
			hero  uint64
		}{{"before the map", 0, strikeHero}, {"right after the map", 1, strikeHero}, {"before the map, another hero", 0, tankHero}} {
			a := newBenchWith(t, game, nil)
			p, other := a.join(1, "blue", 0), a.join(2, "red", 1)
			if c.early == 0 {
				a.pick(p, c.hero)
			}
			a.m.MapLoaded(p, a.now)
			a.m.MapLoaded(other, a.now)
			if c.early == 1 {
				a.pick(p, c.hero)
			}
			a.pick(other, chargeHero)
			for i := 0; i < 90*62 && !(p.hasBody && other.hasBody); i++ {
				a.step()
			}
			if !p.hasBody || p.hero.GUID != c.hero {
				t.Errorf("%s, %s: the pick %X made body %v of hero %X", m.name, c.name, c.hero, p.hasBody, p.hero.GUID)
			}
		}
	}
}
