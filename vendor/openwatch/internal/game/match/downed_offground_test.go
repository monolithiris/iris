// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
)

// A player who goes down on ground that kills nobody but is off the map's main walkable part (a ledge or a roof a push sent him to) is put back
// on the last main ground he stood on, and a teammate revives him there. Catches: STUConfigVarIsPositionOnMainPathIsland answered
// as "nothing kills here", which left him where no one can go until his countdown lost the mission.
func TestADownOffTheMainGroundIsBroughtBack(t *testing.T) {
	for _, c := range []struct {
		name  string
		start func(t *testing.T) (*bench, *Player, *Player)
	}{
		{"Storm Rising", func(t *testing.T) (*bench, *Player, *Player) {
			a, players := stormBench(t, guidname.CardStormRisingStoryNormal, 2, true)
			a.stormToPlay(players)
			return a, players[0], players[1]
		}},
		{"Uprising", func(t *testing.T) (*bench, *Player, *Player) {
			a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 2, true)
			a.uprisingToPlay(players)
			return a, players[0], players[1]
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, p, q := c.start(t)
			play := func(seconds float64) { // the games send their commands, which a body's script runs on
				for end := a.now + seconds; a.now < end; a.run(0.016) {
					for _, o := range []*Player{p, q} {
						o.TakeCommands([]commands.Command{{Frame: commandsOf(o) + 1, Subframe: commands.NoSubframe}})
					}
				}
			}
			play(5)
			home := p.feet()
			if !a.m.onMainIsland(home) {
				t.Fatalf("the player starts at %.1f, off the main ground", home)
			}
			w, off, nearest := a.m.baseWorld(), [3]float64{}, math.Inf(1)
			for x := home[0] - 40; x <= home[0]+40; x++ {
				for z := home[2] - 40; z <= home[2]+40; z++ {
					g, ok := w.Ground(x, z, home[1]+12, home[1]-12, collision.Mover)
					at := [3]float64{x, g.Y, z}
					if !ok || g.Normal[1] < 0.9 || !a.m.bodySafeGround(at) || a.m.onMainIsland(at) || flat(at, home) < 8 {
						continue
					}
					if d := flat(at, home); d < nearest {
						off, nearest = at, d
					}
				}
			}
			if math.IsInf(nearest, 1) {
				t.Fatal("no such ground near the start")
			}
			play(1)
			p.mover.Relocate(off)
			play(1)
			a.m.combat.Kill(p, nil)
			play(3)
			if !a.m.combat.IsDead(p) || !a.m.onMainIsland(p.feet()) || flat(p.feet(), home) > 3 {
				t.Fatalf("down at %.1f he lies at %.1f, want by his last main ground %.1f", off, p.feet(), home)
			}
			q.mover.Relocate([3]float64{p.feet()[0] + 1.5, p.feet()[1], p.feet()[2]})
			body := p.body
			for end := a.now + 20; a.now < end && p.body == body && a.m.combat.IsDead(p); {
				play(0.1)
			}
			if a.m.combat.IsDead(p) {
				t.Fatal("his teammate did not revive him")
			}
		})
	}
}
