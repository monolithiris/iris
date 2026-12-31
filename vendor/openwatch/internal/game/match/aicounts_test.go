// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// Catches: the mode graphs' two AI counts unanswered (0x100B n289 and n306, 0x197B n187 and n200 stack them onto #14603 and
// #14726: the census's most null classes), so 0x128A n57 and 0x0E62 n88 compared null. STUConfigVarGetNumAIBotEntities is every
// AI controller the match holds, whatever its team: a living unit's, a dead unit's until the unit is taken away, and a unit's a
// graph's CreateEntity made; STUConfigVarGetNumAISpawnDataEntities only the units of a spawn job.
func TestTheModeCountsTheMatchsAIEntities(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	count := func(class string) any { return a.m.mode.Comp.World.Native(expr.Config{"$": class}, nil) }
	bots0, spawned0 := count("STUConfigVarGetNumAIBotEntities"), count("STUConfigVarGetNumAISpawnDataEntities")
	if bots0 == nil || spawned0 == nil {
		t.Fatalf("the counts are not answered: %v, %v", bots0, spawned0)
	}
	alive := unitAt(a, p, guidname.HeroTrooper, 30)
	dead := unitAt(a, p, guidname.HeroTrooper, 31)
	hero, _ := a.m.spawnable().Get(guidname.HeroTrooper)
	at := p.feet()
	made, ok := a.m.madeSet().MakeEntity(nodes.Making{Definition: hero.Body, Maker: GameModeEntity, HasTeam: true, Team: 1,
		Position: expr.Vec3{X: at[0] + 32, Y: at[1], Z: at[2]}})
	if alive == nil || dead == nil || !ok {
		t.Fatalf("could not stage the units: %v, %v, %v", alive, dead, ok)
	}
	a.run(0.5) // a made body is a combat target from its first step
	a.m.scriptHealth(dead.ID, -1e6)
	a.run(0.1)
	if !dead.Died() || dead.Gone() || a.m.made.Get(made) == nil {
		t.Fatal("the dead unit's body is not held")
	}
	if got, want := expr.ToInt(count("STUConfigVarGetNumAIBotEntities"), -1), expr.ToInt(bots0, 0)+3; got != want {
		t.Errorf("AI bot entities %d, want %d (alive, dead, made)", got, want)
	}
	if got, want := expr.ToInt(count("STUConfigVarGetNumAISpawnDataEntities"), -1), expr.ToInt(spawned0, 0)+2; got != want {
		t.Errorf("AI spawn data entities %d, want %d (alive, dead)", got, want)
	}
}
