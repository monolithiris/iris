// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package shapetest is model shapes for the tests that stand a map's objects up where no game is installed: a box, and the wall,
// the door, the slab and the crate made of it. With the game the server reads such shapes from the models
// (collision.Library.ObjectShapes); a test hands these to the library instead (Library.GiveObject), or casts rays at them
// itself (collision.ObjectBody). Only test files use it.
package shapetest

import (
	"openwatch/internal/game/collision"
	"openwatch/internal/game/props"
)

// The masks the shapes here carry, as the game's own objects carry them: a spawn wall's stops the bodies of one team (the team's
// proxy bit, 0x08 or 0x10) and no shot; a door has shapes for the bodies of both teams and shapes of their own for the shots
// (0x40); anything else here stops both.
const (
	WallTeam0  = 0x88
	WallTeam1  = 0x90
	DoorBodies = 0x98
	DoorShots  = 0x1FC4
	Solid      = 0x80 | collision.Kept
)

// Box is a closed box from low to high in model space (props.BoxMesh).
func Box(low, high props.Vec, mask int) props.Shape { return props.BoxMesh(low, high, mask) }

// OnNode is the shape hung on a node of its model: a body that stands on it is kept in that node's frame (the parent's
// sub-index).
func OnNode(s props.Shape, node uint32) props.Shape {
	s.Node = node
	return s
}

// Wall is a wall: 20 m wide along x, from 1 m under its origin to 10 m over it, 0.3 m thick from z = 0 on, with the mask
// (WallTeam0 or WallTeam1 for a spawn wall of a team, Solid for one that stops everybody and the shots).
func Wall(mask int) []props.Shape {
	return []props.Shape{Box(props.Vec{-10, -1, 0}, props.Vec{10, 10, 0.3}, mask)}
}

// Door is a shut door: 4 m wide along x, 3 m high from its origin, 0.4 m thick around z = 0, with one shape that stops the bodies
// and one of the same size that stops the shots.
func Door() []props.Shape {
	low, high := props.Vec{-2, 0, -0.2}, props.Vec{2, 3, 0.2}
	return []props.Shape{Box(low, high, DoorBodies), Box(low, high, DoorShots)}
}

// Panels is Door opened: its two halves, 2 m wide each, slid apart along x by travel (m) each, with a gap of twice that between them; at 0
// or less it is Door itself. Each half has a shape for the bodies and one for the shots, as Door has.
func Panels(travel float64) []props.Shape {
	if travel <= 0 {
		return Door()
	}
	var out []props.Shape
	for _, left := range []float32{float32(-2 - travel), float32(travel)} {
		low, high := props.Vec{left, 0, -0.2}, props.Vec{left + 2, 3, 0.2}
		out = append(out, Box(low, high, DoorBodies), Box(low, high, DoorShots))
	}
	return out
}

// Slab is a platform to stand on: 6 m by 6 m around its origin, its top 1 m over it and its underside 0.5 m over it. It stops
// bodies and shots.
func Slab() props.Shape {
	return Box(props.Vec{-3, 0.5, -3}, props.Vec{3, 1, 3}, Solid)
}

// Crate is a prop: a cube of 1 m standing on its origin, which stops bodies and shots.
func Crate() []props.Shape {
	return []props.Shape{Box(props.Vec{-0.5, 0, -0.5}, props.Vec{0.5, 1, 0.5}, Solid)}
}
