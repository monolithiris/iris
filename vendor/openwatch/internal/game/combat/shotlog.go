// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"fmt"
	"math"

	"openwatch/internal/vec"
)

// The shot log (OW174_SHOT_LOG): one line when a projectile ends, with the angle it left the shooter's aim at (to the
// right or the left of it), how it ended and the nearest it came to each enemy body's hit volumes. It is how the
// pattern of a volley (a fan of projectiles) is held against what the client shows.

func (c *Combat) shotLogging() bool { return c.cfg.ShotLog != nil && c.cfg.ShotLog() }

func hex32(v uint32) string { return fmt.Sprintf("%08X", v) }

func volumeNote(head bool) string {
	if head {
		return " (head)"
	}
	return ""
}

// noteNear keeps, for every enemy, the nearest this step of the flight came to the body (sampled along the step: 8
// points a step, a few centimetres apart).
func (c *Combat) noteNear(r *Rocket, m move, hit bool) {
	if !c.shotLogging() {
		return
	}
	if r.near == nil {
		r.near = map[uint32]nearest{}
	}
	const samples = 8
	for _, target := range c.enemies(r.Shooter) {
		name := target.Entity
		for i := 0; i <= samples; i++ {
			along := m.length * float64(i) / samples
			gap := target.Gap(Along(m.from, m.direction, along))
			if n, ok := r.near[name]; !ok || gap < n.gap {
				label := "player"
				if target.Bot != nil {
					label = target.Bot.Name
				}
				r.near[name] = nearest{gap: gap, along: r.Path + along, name: label + " " + hex32(name)}
			}
		}
	}
}

// logShot writes the projectile's line.
func (c *Combat) logShot(r *Rocket, how string) {
	if !c.shotLogging() {
		return
	}
	cos := max(-1, min(1, vec.Dot(r.Aim, r.Direction)))
	angle := math.Acos(cos) * 180 / math.Pi
	side := "centre"
	cross := Vec{r.Aim[1]*r.Direction[2] - r.Aim[2]*r.Direction[1], r.Aim[2]*r.Direction[0] - r.Aim[0]*r.Direction[2], 0}
	switch {
	case angle < 0.05:
	case cross[1] > 0:
		side = "right"
	default:
		side = "left"
	}
	line := fmt.Sprintf("[shot] %d/%d %.2f deg %s, flew %.1f m from (%.2f %.2f %.2f): %s", r.Index+1, max(1, r.Count), angle, side,
		r.Path, r.Start[0], r.Start[1], r.Start[2], how)
	for _, n := range r.near {
		line += fmt.Sprintf("; nearest %s %.2f m at %.1f m", n.name, n.gap, n.along)
	}
	c.cfg.Log.Infof("%s", line)
}
