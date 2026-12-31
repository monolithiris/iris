// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import "openwatch/internal/game/props"

// GiveObject puts a model in the library as ObjectShapes keeps one it has read from the game: the shapes of a definition's
// model, in model space, and the frames of the nodes its parts hang on (nil: none). It is how a test stands a map's objects up
// where no game is installed (package shapetest); the server reads every model from the player's game and never calls it.
func (l *Library) GiveObject(definition uint64, shapes []props.Shape, frames map[uint32]props.Frame) {
	l.objectMu.Lock()
	defer l.objectMu.Unlock()
	l.objectShapes[definition] = shapes
	l.objectFrames[definition] = frames
}
