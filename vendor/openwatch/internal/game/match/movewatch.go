// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/eventlog"
)

// The thresholds of the movement lines (eventlog.Moved), per command frame of 16 ms.
const (
	moveAirJump  = 2.0  // m/s of up speed gained in one frame in the air: a second jump (free fall takes ~0.3 a frame)
	moveHoldPull = 0.08 // m/s of up speed lost a frame at most while gravity is held off: under half of free fall's
	moveHoldRun  = 20   // frames of it in a row before the line (a jump's top is two or three)
	moveDrop     = 18.0 // m/s down: no fall from a jump on flat ground reaches it
	moveFast     = 16.0 // m/s over the ground: past a run, a sprint and a roll
	moveFastEnd  = 10.0 // under it the next fast stretch logs again
)

// moveWatch turns the owner's body's speed after each command's step into movement lines a matrix row is judged by: what the
// server's mover did for a movement passive that has no Ability state (Genji's double jump, Echo's glide, Lucio's wall ride).
type moveWatch struct {
	seen            bool
	air, wall, fast bool
	dropped         bool
	vy              float64
	slow            int
	slowLogged      bool
	knocked         int // the mover's KnockedUntil at the last step (eventlog.OwnKnock)
}

func (w *moveWatch) step(frame int, air, wall bool, v [3]float64) {
	prev := *w
	w.seen, w.air, w.wall, w.vy = true, air, wall, v[1]
	if !prev.seen {
		return
	}
	switch {
	case air && !prev.air && v[1] > 0.5:
		eventlog.Moved("take-off", frame, v[1])
	case air && prev.air && !wall && !prev.wall && v[1]-prev.vy > moveAirJump: // a wall's climb lifts too
		eventlog.Moved("air-jump", frame, v[1])
	}
	if air && !wall && v[1]-prev.vy > -moveHoldPull { // a glide, a hover, a slow descent
		w.slow++
	} else {
		w.slow, w.slowLogged = 0, false
	}
	if w.slow >= moveHoldRun && !w.slowLogged {
		w.slowLogged = true
		eventlog.Moved("air-hold", frame, float64(w.slow))
	}
	if wall && !prev.wall {
		eventlog.Moved("wall", frame, v[1])
	}
	if !air {
		w.dropped = false
	}
	if air && v[1] < -moveDrop && !w.dropped {
		w.dropped = true
		eventlog.Moved("fast-drop", frame, v[1])
	}
	flat := math.Hypot(v[0], v[2])
	if flat > moveFast && !w.fast {
		w.fast = true
		eventlog.Moved("fast", frame, flat)
	} else if flat < moveFastEnd {
		w.fast = false
	}
}
