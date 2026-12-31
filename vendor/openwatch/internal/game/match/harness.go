// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/collision"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/nodes"
)

// ScriptMovement is the statescript side of one command frame for a body stepped outside a match (the agreement harness), after
// its script ran that frame: the same order as Match's command loop (movement.go): the controllers for the next tick
// (trackControllers), the free flight (trackFlight), then the movement mods, state pushes and thrusts the script has on now.
func ScriptMovement(mv *mover.Mover, script *driver.BodyScript, frame int) {
	trackControllers(mv, script)
	trackFlight(mv, script)
	trackTopDown(mv, script) // a top-down view state on: the mover runs class 13 (mods.go)
	thrusts := statescriptThrusts(script.Comp)
	mods, pushes := script.HoldEndMods(statescriptMovement(script.Comp, mv))
	mv.TrackMods(mods, frame)
	mv.TrackStatePushes(pushes, frame)
	mv.TrackThrusts(thrusts, frame)
}

// HarnessCollision is a map's collision as a body's script outside a match gets it (scriptCollision): the casts, sweeps and
// placement sweeps run on the map's triangles; there are no standing map objects (sweepObjects of no match is empty). Nil for no
// world.
func HarnessCollision(w *collision.World) driver.Collision {
	if w == nil {
		return nil
	}
	return driverCollision{w: w}
}

// HarnessMovement is the body's movement state after its command for a body stepped outside a match, as the match gives its
// script (bodyMovement): the graphs' TrackMovement and the movement actions (STUStatescriptActionMovementMod) read it.
func HarnessMovement(mv *mover.Mover) *nodes.Movement { return bodyMovement(mv) }

// WireHarnessMoves gives a body's script outside a match the dashes, rewinds and velocity entries that wireKitMoves gives a
// player's: dashes and rewinds go to the mover at once, entries are kept for HangHarnessPushes after the script's run.
func WireHarnessMoves(mv *mover.Mover, script *driver.BodyScript, pushes *[]mover.VelocityEntry) {
	script.World.Pushes = func(entries []mover.VelocityEntry) { *pushes = append(*pushes, entries...) }
	script.World.Moves = func(k driver.KitMove) {
		if k.Dash != nil {
			mv.Dash(mover.Blink(*k.Dash))
		} else {
			mv.Rewind(k.To, k.Hold)
		}
	}
}

// HangHarnessPushes is hangPushes for WireHarnessMoves' entries: each acts on the next frame alone.
func HangHarnessPushes(mv *mover.Mover, pushes *[]mover.VelocityEntry, frame int) {
	for _, e := range *pushes {
		e.Start, e.End, e.ID[2] = frame+1, frame+2, frame+1
		mv.HangVelocity(e)
	}
	*pushes = nil
}
