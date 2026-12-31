// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/gamehost"
)

// runsGraph reports whether a player's body script has an instance of the graph.
func runsGraph(p *Player, graph int) bool {
	if p.bodyScript == nil {
		return false
	}
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph != nil && inst.Graph.Index == graph {
			return true
		}
	}
	return false
}

// Catches: the Biotic Grenade's aura (0x267, graph 0x0C71) picking its enemy branch 0x0C72 for a teammate or never reaching one:
// C71 n2 asks STUConfigVarIsAlliedTo (friendly) of the sender and the body and plays 0x0B99 for a friend; the enemy takes 0x0C72.
func TestBioticGrenadeStartsTheFriendBranchOnATeammate(t *testing.T) {
	t.Parallel()
	var ana uint64
	for _, h := range testDeps(t).Spawnable.All() {
		if h.Name == "Ana" && !h.NPC {
			ana = h.GUID
		}
	}
	if ana == 0 {
		t.Skip("no Ana in the data")
	}
	for _, c := range []struct {
		name  string
		team  gamehost.BotTeam
		graph int
		pitch int // down to the bot: the teammate stands near, the enemy farther
	}{{"teammate", gamehost.BotSelf, 0xB99, 3000}, {"enemy", gamehost.BotEnemy, 0xC72, -1000}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			// a floor: a grenade that passes a full-health teammate (the impact's filter) bursts on the ground beside it
			library := floorLibrary(t, practice([2]int{1, 1}))
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", ana, 0})
			p := s.order[0]
			// passive: a Reinhardt bot's AI holds up his Barrier Field, whose hit volumes (its impact model) take the enemy's grenade
			// and whose blocking keeps the burst off him; this asks of the branch, not of a shielded body
			b := spawnBotOf(t, s, p, chargeHero, gamehost.BotOptions{Team: c.team, Passive: true})
			s.drive(1, actor{p, steady(input{})})
			dx, dz := b.mover.Position[0]-p.mover.Position[0], b.mover.Position[2]-p.mover.Position[2]
			yaw := wrapYaw(int(math.Round(math.Atan2(dx, dz) * 65536 / (2 * math.Pi))))
			s.drive(0.1, actor{p, steady(input{yaw: yaw, pitch: c.pitch})})
			s.drive(0.05, actor{p, steady(input{buttons: 0x10, held: true, yaw: yaw, pitch: c.pitch})})
			seen := false
			for i := 0; i < 250 && !seen; i++ {
				s.drive(0.016, actor{p, steady(input{yaw: yaw, pitch: c.pitch})})
				seen = runsGraph(b, c.graph)
			}
			if !seen {
				var pg, bg []int
				for _, inst := range p.bodyScript.Comp.Instances() {
					pg = append(pg, inst.Graph.Index)
				}
				for _, inst := range b.bodyScript.Comp.Instances() {
					bg = append(bg, inst.Graph.Index)
				}
				t.Logf("player graphs %X; bot graphs %X", pg, bg)
				t.Fatalf("the %s never ran graph %X after the grenade (bot at %v, player at %v)", c.name, c.graph, b.mover.Position, p.mover.Position)
			}
		})
	}
}
