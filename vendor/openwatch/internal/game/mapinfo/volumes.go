// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapinfo

import (
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/guid"
)

// VolumesReply is the answer to map.volumes.
type VolumesReply struct {
	Map     string   `json:"map"`
	Volumes []Volume `json:"volumes"`
}

// Volume is a damage area of the map (mapobjs.Volume).
type Volume struct {
	Placeable  int     `json:"placeable"`
	Identifier string  `json:"identifier"`
	Amount     float64 `json:"amount"`
	Lethal     bool    `json:"lethal"`
	Flags      [2]int  `json:"flags"`
	Boxes      []Box   `json:"boxes"`
}

// Box is a shape of a damage area (graph.Box): an oriented box, or with Shape "sphere" (Centre, Radius) or "capsule" (Rotation,
// Centre, Length, Radius).
type Box struct {
	Shape    string     `json:"shape,omitempty"`
	Centre   [3]float64 `json:"centre"`
	Half     [3]float64 `json:"half"`
	Rotation [4]float64 `json:"rotation"`
	Length   float64    `json:"length,omitempty"`
	Radius   float64    `json:"radius,omitempty"`
}

// shapeName is the name a reply gives a shape that is no box.
var shapeName = map[graph.Shape]string{graph.SphereShape: "sphere", graph.CapsuleShape: "capsule"}

// Volumes describes a map's damage areas: those of one game mode, or with no mode given every one.
func (s Source) Volumes(mapGUID uint64, mode *uint64) (VolumesReply, error) {
	first, ok := s.Graphs.FirstEntity(mapGUID)
	if !ok {
		return VolumesReply{}, ErrNoMap
	}
	reply := VolumesReply{Map: guid.Format(mapGUID), Volumes: []Volume{}}
	for _, v := range s.Table.EveryVolume(mapGUID) {
		if s.stands(mode, v.Identifier) {
			reply.Volumes = append(reply.Volumes, describeVolume(v, first))
		}
	}
	return reply, nil
}

func describeVolume(v mapobjs.Volume, first int) Volume {
	boxes := make([]Box, len(v.Boxes))
	for i, b := range v.Boxes {
		boxes[i] = Box{
			Shape:    shapeName[b.Shape],
			Centre:   place(b.Centre),
			Half:     place(b.Half),
			Rotation: quat(b.Rotation),
			Length:   b.Length,
			Radius:   b.Radius,
		}
	}
	return Volume{
		Placeable:  v.Placeable - first,
		Identifier: short(v.Identifier),
		Amount:     v.Amount,
		Lethal:     v.Lethal(),
		Flags:      [2]int{int(v.Flags[0]), int(v.Flags[1])},
		Boxes:      boxes,
	}
}
