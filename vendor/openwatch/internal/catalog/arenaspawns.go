// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package catalog

import (
	"math"
	"slices"
	"sort"

	"openwatch/internal/game/guidname"
)

// teamArenaModes are the team modes whose players spawn at the free-for-all points of a map (the spawn points that carry tag
// 0x413, tag.free_spawn: catalog.Install.FreeSpawns) and not in team rooms: Team Deathmatch. Its mode graph 0xF60 plays the spawn chooser
// 0xF63 (pos 48), which keeps the entities tagged 0x413 (0xF63 pos 0) and picks one of them for each player it is asked about;
// and it destroys the spawn rooms that lie inside its arena and leaves the others shut (the doors of King's Row's cinema get no
// order to open), so a team put in its room of the map's other mode would stand behind doors for the whole match.
var teamArenaModes = map[uint64]bool{
	guidname.ModeTeamDeathmatch: true,
}

// arenaSpawns are a map's free-for-all points for a team mode: half of them for each team. The game's chooser scores the points
// for every spawn (how near the player's team is, how far the other one, what the other team sees); it is not run here, and a
// player keeps one point for the match as in every mode (docs/KNOWN-GAPS.md, gap-modes). So that the teams do not start among
// each other, the points are laid along the line through the two that are farthest apart, team 0 takes the half at one end and
// team 1 the half at the other, each from its end inwards.
func arenaSpawns(free []Spawn) []Spawn {
	points := slices.Clone(free)
	if len(points) < 2 {
		return points
	}
	a, b, far := 0, 1, -1.0
	for i := range points {
		for j := i + 1; j < len(points); j++ {
			if d := distance(points[i].Position, points[j].Position); d > far {
				a, b, far = i, j, d
			}
		}
	}
	from, to := points[a].Position, points[b].Position
	along := func(p [3]float64) float64 {
		return (p[0]-from[0])*(to[0]-from[0]) + (p[1]-from[1])*(to[1]-from[1]) + (p[2]-from[2])*(to[2]-from[2])
	}
	sort.SliceStable(points, func(i, j int) bool { return along(points[i].Position) < along(points[j].Position) })
	half := len(points) / 2
	out := make([]Spawn, 0, len(points))
	for i := 0; i < half; i++ {
		points[i].Team = 0
		out = append(out, points[i])
	}
	for i := len(points) - 1; i >= half; i-- {
		points[i].Team = 1
		out = append(out, points[i])
	}
	return out
}

func distance(a, b [3]float64) float64 {
	return math.Sqrt((a[0]-b[0])*(a[0]-b[0]) + (a[1]-b[1])*(a[1]-b[1]) + (a[2]-b[2])*(a[2]-b[2]))
}
