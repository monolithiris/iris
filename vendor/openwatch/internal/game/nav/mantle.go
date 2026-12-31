// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

// MantlePath is the timed move controller's path query. Both ends are put on the
// floor first, voxel by voxel over the free volume (InVolume), and each is the floor point of its voxel:
// - the body: a voxel outside the free volume
// goes to the ground below the free volume (groundVoxel) and one voxel up; a voxel in it stays;
// - the point:
// the ground (groundVoxel, the voxel itself when there is none) and one voxel up, always.
//
// The path finder joins them as a list of voxels, which makes into points: the first voxel's, every voxel
// where the step's direction changes and the last one's, each a voxel's middle; the first point is then
// the body's floor point. False when no way joins them: the finder then stores nothing (the
// store skipped).
// CODE for the ends; the shape checked in game (2026-11-14, Widowmaker's pull ends on Workshop Expanse: the body's and the
// point's floor points one voxel over the walkable one, the path [body, the point's voxel middle]).
// The search is SearchVoxels (voxelsearch.go). The end's re-snap after the query is
// the mover's (mover.mantleResnap): it runs for an AI host only (component 0x56), so a player's path is this one.
func (g *Grid) MantlePath(from, point [3]float32) ([][3]float32, bool) {
	body := g.floorBody(from)
	ground, _ := g.groundVoxel(VoxelOf(point))
	end := Voxel{ground.X, ground.Y + 1, ground.Z}
	way, ok := g.SearchVoxels(body, end)
	if !ok {
		return nil, false
	}
	out := WayPoints(way)
	out[0] = floorPoint(body)
	return out, true
}

// groundVoxel is the client's floor search: from a voxel outside the free volume up to the last one
// under it (the next four voxels up looked at), from one in it down to the first one outside it (three down); false, and the
// voxel itself, when the search ends first.
func (g *Grid) groundVoxel(v Voxel) (Voxel, bool) {
	w := v
	if !g.InVolume(v) {
		for range 4 {
			up := Voxel{w.X, w.Y + 1, w.Z}
			if g.InVolume(up) {
				return w, true
			}
			w = up
		}
		return v, false
	}
	for range 3 {
		w.Y--
		if !g.InVolume(w) {
			return w, true
		}
	}
	return v, false
}

// voxelMiddle is a voxel's middle on every axis.
func voxelMiddle(v Voxel) [3]float32 { return voxelPoint(v, VoxelY*0.5) }
