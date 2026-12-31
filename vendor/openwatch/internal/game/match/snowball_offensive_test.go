// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

func TestSnowballOffensiveReleasesBothTeamsAfterLoading(t *testing.T) {
	const (
		ecopointWinter = 0x080000000000070D
		modeGraph      = 0xCE4
		readyState     = 65 // GameModeReady, UID 751
	)
	game, ok := testDeps(t).Maps.Find(ecopointWinter, guidname.ModeMeisSnowballOffensive, "Mei's Snowball Offensive", false, []int{6, 6})
	if !ok {
		t.Fatal("the catalog refuses Snowball Offensive on Ecopoint")
	}
	a := newCustomBench(t, game, Custom{On: true, Owner: 1})
	blue, red := a.join(1, "Blue", 0), a.join(2, "Red", 1)
	a.ackDelay(blue, 2, nil)
	a.ackDelay(red, 2, nil)
	blueView, redView := viewOf(t, a, blue), viewOf(t, a, red)
	a.m.MapLoaded(blue, a.now)
	a.m.MapLoaded(red, a.now)
	a.run(12)
	blueReady := blueView.Edges(GameModeEntity, modeGraph, readyState)
	redReady := redView.Edges(GameModeEntity, modeGraph, readyState)
	if len(blueReady) == 0 || !blueReady[0].On || len(redReady) == 0 || !redReady[0].On {
		t.Fatalf("GameModeReady did not reach both clients: blue %v, red %v", blueReady, redReady)
	}
	a.m.StartGameMode()
	for end := a.now + 30; a.now < end && !a.m.modePlay.playing; {
		a.run(0.25)
	}
	if !a.m.modePlay.playing || modeStage(a) != 2 {
		t.Fatalf("the first round did not start (stage %d)", modeStage(a))
	}
	for _, p := range []*Player{blue, red} {
		if !p.hasBody || p.hero.GUID != guidname.HeroMei || instanceOf(p, 0xCD4) == nil {
			t.Errorf("%s did not get Mei with the snowball blaster", p.name)
		}
	}
}
