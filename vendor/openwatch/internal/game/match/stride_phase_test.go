// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/gamehost"
)

// A strafing body's base clip plays at its stride phase, not at its first frame: the client's biped updater moves the phase by the
// body's ground speed over the clip's stride (animset.StrideStep) and its clip node reads its time from it. LIVE
// (walkPhaseReads): a strafing Soldier bot's posed skeleton (dll/probes/entxf.cpp skelall, the pose its hit shapes follow) fitted
// to his rig's baked clip samples gave these times in his right strafe clip 0x1EEC, in lengths of the clip, at these metres from
// where the strafe began (rows on the rig's baked samples, fit under 6 mm; run 20261114-194453, an old server's build). They follow
// the metres over his 3.483 m stride less 0.025, the one frame his pose lags his place.
var walkPhaseReads = [][2]float64{{0.789, 0.200}, {1.447, 0.395}, {2.837, 0.795}, {3.522, 0.965}, {4.275, 0.205}, {4.960, 0.400}, {5.673, 0.605}}

func TestAStrafingBotsClipPlaysAtItsStridePhase(t *testing.T) {
	a, p := botPressBench(t)
	bot := spawnTestBot(t, a, p, "Soldier: 76", gamehost.BotEnemy)
	a.run(1)
	if _, err := a.m.PressWithBot(p, gamehost.BotPress{Which: gamehost.BotWhich{Team: gamehost.WhichEnemy}, Ticks: 70, Keep: true, Right: 127}); err != nil {
		t.Fatal(err)
	}
	from := bot.mover.Position
	worst := 0.0
	for _, r := range walkPhaseReads {
		for at := 0; ; at++ {
			pos := bot.mover.Position
			if math.Hypot(pos[0]-from[0], pos[2]-from[2]) >= r[0] {
				break
			}
			if at > 200 {
				t.Fatalf("the bot did not strafe %.3f m", r[0])
			}
			a.step()
		}
		pose := a.m.entityPose(bot.body)
		length := float64(gamedatatest.Graphs(t).BlendSet(pose.set).Seconds[pose.clip])
		phase := pose.seconds / length
		off := math.Abs(math.Mod(phase-r[1]+1.5, 1) - 0.5)
		t.Logf("%.3f m: clip %X at %.3f of its length, the client's %.3f", r[0], pose.clip, phase, r[1])
		worst = max(worst, off)
	}
	if worst > 0.08 {
		t.Errorf("the strafing bot's clip time is up to %.3f of a loop off its client's", worst)
	}
}
