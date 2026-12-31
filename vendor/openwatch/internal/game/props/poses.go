// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

// BonePose is where an idle animation holds a bone, how it turns it, or both: the mean of the bone's tracks
// (graph.Store.IdlePose). A model that has the idle animation component carries its bodies
// on the animated bones in the client (docs/MAP-OBJECTS.md, "What the client builds for a model"), so pose puts these on the model
// before its bodies are placed.
type BonePose struct {
	Position    Vec
	HasPosition bool
	Rotation    Quat
	HasRotation bool
	// Stored marks Position as the bone's whole local translation, whatever its distance from the bind pose, where it is otherwise
	// judged (posesStored) whether positions are translations or offsets. The samples of a clip are such: sample 0 of a door's
	// opening is the bind pose itself, and a far bone that the clip carries closer to zero than to its bind would be judged an offset.
	Stored bool
}
