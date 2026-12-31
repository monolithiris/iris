// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import "openwatch/internal/game/props"

// PosedShapes answers a definition's shapes with its model's bones in the poses given.
type PosedShapes func(poses map[uint32]props.BonePose) []props.Shape

// ObjectShapesPosed are ObjectShapes with the bones where the poses put them (a clip's sample, graph.Clip.Poses): a door's hulls at a
// moment of its animation. Nil when there is no model to pose: ObjectShapes has not read it yet, no clip moves it, or it failed to
// read a second time.
func (l *Library) ObjectShapesPosed(definition uint64, poses map[uint32]props.BonePose) []props.Shape {
	l.objectMu.RLock()
	given, data := l.objectPosed[definition], l.objectModels[definition]
	rig, packed := l.objectRigs[definition]
	l.objectMu.RUnlock()
	if given != nil {
		return given(poses)
	}
	if packed {
		return rig.Posed(poses)
	}
	if data == nil {
		return nil
	}
	rig, read := l.readRig(definition, data)
	if !read {
		return nil
	}
	return rig.Posed(poses)
}

// readRig is the rig of a clip-moved definition whose model came from the install (no pack), read from the model file once and kept
// (objectRigs): a door's every pose of its clip asked for the rig, and reading it again each time was a quarter of a bot match's tick
// (the model's whole shape list, twice a pose). The rig is the one ModelShapesPosed and ModelNodeFrames made of the file: the nodes do
// not depend on the category, as a pack's rig, read with Kept, already answers both.
func (l *Library) readRig(definition uint64, data []byte) (props.Rig, bool) {
	rig, err := props.ModelRig(data, Kept)
	if err != nil {
		l.log.Warnf("the model of definition %#x posed: %v", definition, err)
		return props.Rig{}, false
	}
	l.objectMu.Lock()
	l.objectRigs[definition] = rig
	l.objectMu.Unlock()
	return rig, true
}

// GivePosed gives ObjectShapesPosed its answer for a definition, for a PC without the game: GiveObject's counterpart for hulls a clip moves.
func (l *Library) GivePosed(definition uint64, posed PosedShapes) {
	l.objectMu.Lock()
	defer l.objectMu.Unlock()
	l.objectPosed[definition] = posed
}

// ObjectFramesPosed are ObjectFrames with the bones moved by poses: the frames of the nodes a door's hulls hang on at a moment of its
// collision animation, where a hero standing on a leaf is kept (the parent's sub-index). Nil for a definition whose model was not
// read (ObjectShapes reads it first), a test's given shapes, or a model that does not read again.
func (l *Library) ObjectFramesPosed(definition uint64, poses map[uint32]props.BonePose) map[uint32]props.Frame {
	l.objectMu.RLock()
	data := l.objectModels[definition]
	rig, packed := l.rigs[definition]
	if !packed {
		rig, packed = l.objectRigs[definition]
	}
	l.objectMu.RUnlock()
	if packed {
		return rig.NodeFrames(poses)
	}
	if data == nil {
		return nil
	}
	rig, read := l.readRig(definition, data)
	if !read {
		return nil
	}
	return rig.NodeFrames(poses)
}
