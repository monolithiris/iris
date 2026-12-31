// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
)

// Guards (live 2026-11-21 round 18b, "the push z looks mirrored"): a Concussion Mine thrown at a bot 2.6 m ahead along an aim off
// both axes (yaw 54.7 deg, aim (0.82, 0.58) in x, z) sticks on the bot's near side and its blast (0x096B n2, centre the mine)
// sends the bot on along the aim and Junkrat back against it. The live flight 75 deg off the aim came from where the mine lay
// (beside the bot's axis, whose sideways move of the centre, knock.go velocity step 2, turns the push), not from a sign of the push.
func TestAConcussionMineOffTheAxesPushesTheBotAlongTheAim(t *testing.T) {
	t.Parallel()
	const gap, deg = 2.6, 54.7
	c := knockCase{"Junkrat", "Concussion Mine", gap, false, []knockStep{{btnShift, 1}, {0, 50}, {btnSecondary, 1}, {0, 90}}, ""}
	a, p, b, frame := knockBotScene(t, c.hero, 11, knockTune(t, c))
	yaw := deg * math.Pi / 180
	aim := [2]float64{math.Sin(yaw), math.Cos(yaw)}
	at := b.Position
	p.mover.Relocate([3]float64{at[0] - gap*aim[0], at[1], at[2] - gap*aim[1]})
	from, self := b.Position, p.mover.Position
	for _, s := range c.steps {
		for i := 0; i < s.ticks; i++ {
			frame++
			command := knockCommand(frame, s)
			command.Yaw, command.Pitch = int(yaw/(2*math.Pi/65536)), 1200
			p.TakeCommands([]commands.Command{command})
			a.run(0.016)
		}
	}
	along := func(to, start [3]float64) (dist, cos float64) {
		d := [2]float64{to[0] - start[0], to[2] - start[2]}
		dist = math.Hypot(d[0], d[1])
		if dist == 0 {
			return 0, 0
		}
		return dist, (d[0]*aim[0] + d[1]*aim[1]) / dist
	}
	if dist, cos := along(b.Position, from); dist < 3 || cos < 0.95 {
		t.Errorf("the bot went %.2f m at cos %.2f to the aim; want it pushed along the aim", dist, cos)
	}
	if dist, cos := along(p.mover.Position, self); dist < 3 || cos > -0.95 {
		t.Errorf("Junkrat went %.2f m at cos %.2f to the aim; want him pushed back against it", dist, cos)
	}
}
