// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// The world's side of the held flight of a MoveTo (nodes/heldflight.go, mover/pull.go), after commit
// c6a7e5c6 (driver/world.go, driver/mover_modifiers.go).

// CapsuleOffset implements nodes.Capsuled: the mover's offset of a point off a surface of the normal.
func (w *BodyWorld) CapsuleOffset(normal expr.Vec3) (expr.Vec3, bool) {
	if w.Capsule == nil {
		return expr.Vec3{}, false
	}
	o := w.Capsule([3]float64{normal.X, normal.Y, normal.Z})
	return expr.Vec3{X: o[0], Y: o[1], Z: o[2]}, true
}

// CastCapsuleTo implements nodes.Capsuled: the body's capsule cast from one point toward another.
func (w *BodyWorld) CastCapsuleTo(from, to expr.Vec3) (expr.Vec3, bool) {
	if w.CastCapsule == nil {
		return to, false
	}
	at, ok := w.CastCapsule([3]float64{from.X, from.Y, from.Z}, [3]float64{to.X, to.Y, to.Z})
	if !ok {
		return to, false
	}
	return expr.Vec3{X: at[0], Y: at[1], Z: at[2]}, true
}

// HoldFlight implements nodes.FlightHolder: the flight goes to the mover after the command (BodyScript.Held); a flight let go of
// is taken away only when it is the one the world holds (another state's may have begun since).
func (w *BodyWorld) HoldFlight(key [3]int, flight *nodes.HeldFlight) {
	if flight == nil {
		if w.flight != nil && w.flightKey == key {
			w.flight = nil
		}
		return
	}
	held := *flight
	w.flight, w.flightKey = &held, key
}

// FlightStatus implements nodes.FlightHolder: the status of the mover's flight of the key, 0 while it is not hung.
func (w *BodyWorld) FlightStatus(key [3]int) int {
	if w.HeldStatus == nil {
		return 0
	}
	return w.HeldStatus(key)
}

// FlightFramesLeft implements nodes.FlightPeeker: the mover's look-ahead of its held flight (mover.PullFramesLeft).
func (w *BodyWorld) FlightFramesLeft(key [3]int) (int, bool) {
	if w.HeldLeft == nil {
		return 0, false
	}
	return w.HeldLeft(key)
}

// RopeStatus implements nodes.RopeHolder: the status of the mover's rope of the key, 0 while it is not hung or not given.
func (w *BodyWorld) RopeStatus(key [3]int) int {
	if w.RopeStatusOf == nil {
		return 0
	}
	return w.RopeStatusOf(key)
}

// FliesHeld implements nodes.FlightHolder: the command gave the mover's status of its flights.
func (w *BodyWorld) FliesHeld() bool { return w.HeldStatus != nil }

// Flight is the held flight the world holds and its key; nil when none.
func (w *BodyWorld) Flight() (*nodes.HeldFlight, [3]int) { return w.flight, w.flightKey }

// Held is the held flight a MoveTo has given the world, as the configure leaves it in the mover's modifier: the way
// from the body's place at the configure and the top speed (mover.PullDirection, mover.PullTop); nil when none is held.
func (b *BodyScript) Held() (*mover.PullConfig, [3]int) {
	f, key := b.World.Flight()
	if f == nil {
		return nil, [3]int{}
	}
	dest, from := [3]float64{f.Destination.X, f.Destination.Y, f.Destination.Z}, [3]float64{f.From.X, f.From.Y, f.From.Z}
	dir, way := mover.PullDirection(from, dest)
	return &mover.PullConfig{
		Destination: dest, Direction: dir, Top: mover.PullTop(f.Speed, f.Duration, way), Accel: f.Accel, Slow: f.Slow,
		Lateral: f.Lateral, Progress: f.Progress, Stuck: f.Stuck, CapFlat: f.CapFlat, CapUp: f.CapUp, CapTotal: f.CapTotal,
		ExitOnDrop: f.ExitOnDrop, StopPast: f.StopPast, IgnoreBackwards: f.IgnoreBackwards, Entity: f.Entity,
		Local: [3]float64{f.Local.X, f.Local.Y, f.Local.Z},
	}, key
}
