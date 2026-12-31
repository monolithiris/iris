// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"encoding/binary"

	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/stuname"
)

// Hit volumes: what a shot meets of a body, as its model file stores them.
//
// They are entries of the same STUModel list as the physics shapes (m_collisionShapes), with the motion type 1 (m_usage), which the
// client's builders leave out of the physics world and put on another list (at the base, see the
// package notes). An entry names its shape (m_geometry: a sphere STUSphereGeometry {m_point centre, m_radius radius} or a capsule
// STUCapsuleGeometry {m_point1, m_point2 ends, m_radius radius}, a missing point the origin), the bone it hangs on (m_boneID, a
// bone number) and its holder (m_shapeData, the hit-volume class STUHitVolume), whose m_partLabel names the volume's region (a 0DA
// asset; combat_bodies recipe: the body's STUHealthComponent pairs a region with its damage multiplier, the critical
// one 0x0DA000000000000D). The shape is in its bone's frame; the bone's place in the model (Skeleton.Place, the bind pose or a
// clip's pose) puts it in the model's frame (y up, z the model's facing). Gibraltar's tools/modelhits_1.74.py reads the same
// entries and placed the training bot's with the same bind pose.
//
// A model with an impact model (STUModel m_hitVolumeOverride, an asset reference to another 00C file) has its volumes there and not in its
// own list: CODE: its model data is
// [resource +0xB8] when set, else [resource +0xA0], and only that one's entries of motion type 1 are counted and made, of all four
// shape kinds (the switch on [shape +0x20]). INFERRED: +0xB8 is what m_hitVolumeOverride loads into, by the census (every hero's model but
// the training bots' names one; some have no inline volume and all their volumes there) and combat_bodies recipe.
// The bone numbers are the visual model's: MEASURED for the models with both, placed by either skeleton they differ by 0.000.
const (
	motionHit   = 1
	anyCategory = 0xFFFF // a hit volume's mesh takes every triangle: the hit volumes take no include test (rayfilter.ShapesHitVolumes)
	fieldRegion = stuname.M_partLabelHash
	fieldImpact = stuname.M_hitVolumeOverrideHash
)

// HitVolume is one hit volume of a model in the model's frame: a capsule around the segment A-B, a sphere when they are one point,
// or, with Planes, a convex hull (Vertices its corners), or, with Triangles, a triangle mesh (corners in Vertices).
type HitVolume struct {
	A, B   Vec
	Radius float32
	// Bone is the bone number the volume hangs on; Region the region asset its holder names (0: none).
	Bone   uint32
	Region uint64
	// Vertices, Planes (normal, offset: n.p <= d inside) and Triangles (indexes into Vertices) are a hull's or a mesh's.
	Vertices  []Vec
	Planes    [][4]float32
	Triangles [][3]int32
}

// ModelImpact is the impact model a 00C model names (m_hitVolumeOverride), 0 for none: the file of its hit volumes when there is one.
func ModelImpact(data []byte) (impact uint64, err error) {
	defer catch(&err)
	payload := chunks(data)["MSTU"]
	if len(payload) < 16 {
		return 0, nil
	}
	offset, size := int(int64(binary.LittleEndian.Uint64(payload))), int(int64(binary.LittleEndian.Uint64(payload[8:])))
	s := newStructured(clip(payload, offset, offset+size))
	if len(s.fields) == 0 {
		return 0, nil
	}
	raw := s.raw(s.fields[0], fieldImpact)
	if len(raw) < 8 {
		return 0, nil
	}
	return stu.AssetGUID(s.data, fieldImpact, binary.LittleEndian.Uint64(raw)), nil
}

// ModelHitVolumes are the hit volumes a 00C file's own list holds, placed by its skeleton under the pose (a clip's bones by number,
// nil for the bind pose). A volume whose bone the skeleton does not have is left out.
func ModelHitVolumes(data []byte, pose map[uint32]BonePose) ([]HitVolume, error) {
	local, err := ModelHitShapes(data)
	if err != nil || len(local) == 0 {
		return nil, err
	}
	sk, err := ReadSkeleton(data)
	if err != nil {
		return nil, err
	}
	return PoseHitVolumes(sk, local, pose), nil
}

// PoseHitVolumes are hit volumes in their bones' frames (ModelHitShapes) placed in the model's frame by the skeleton under the
// pose (nil: the bind pose); a volume whose bone the skeleton does not have is left out.
func PoseHitVolumes(sk *Skeleton, local []HitVolume, pose map[uint32]BonePose) []HitVolume {
	var out []HitVolume
	for _, v := range local {
		frame, ok := sk.Place(BoneKind<<48|uint64(v.Bone), pose)
		if !ok {
			continue
		}
		out = append(out, placedVolume(v, frame))
	}
	return out
}

// placedVolume is a volume in its bone's frame moved by the bone's place.
func placedVolume(v HitVolume, frame Frame) HitVolume {
	v.A, v.B = moved(v.A, frame), moved(v.B, frame)
	if len(v.Vertices) > 0 {
		corners := make([]Vec, len(v.Vertices))
		for k, c := range v.Vertices {
			corners[k] = moved(c, frame)
		}
		v.Vertices = corners
	}
	if len(v.Planes) > 0 {
		origin := moved(Vec{}, frame)
		planes := make([][4]float32, len(v.Planes))
		for k, pl := range v.Planes {
			n := moved(Vec{pl[0], pl[1], pl[2]}, frame)
			n = Vec{n[0] - origin[0], n[1] - origin[1], n[2] - origin[2]}
			planes[k] = [4]float32{n[0], n[1], n[2], pl[3] + n[0]*origin[0] + n[1]*origin[1] + n[2]*origin[2]}
		}
		v.Planes = planes
	}
	return v
}

// ModelHitShapes are the hit volumes of a 00C model each in its bone's own frame, as the model file stores them (what the graph
// data keeps of a body's model, posed when asked by PoseHitVolumes).
func ModelHitShapes(data []byte) (out []HitVolume, err error) {
	defer catch(&err)
	payload := chunks(data)["MSTU"]
	if len(payload) < 16 {
		return nil, nil
	}
	offset, size := int(int64(binary.LittleEndian.Uint64(payload))), int(int64(binary.LittleEndian.Uint64(payload[8:])))
	s := newStructured(clip(payload, offset, offset+size))
	for _, item := range s.array(0, fieldShapes, 8) {
		if len(item) < 4 {
			continue
		}
		wrapper := i32(item, 0)
		if wrapper < 0 || wrapper >= len(s.hashes) || s.byteOf(s.fields[wrapper], fieldMotion, 0) != motionHit {
			continue
		}
		boneRaw := s.raw(s.fields[wrapper], fieldNode)
		shape := s.ref(wrapper, fieldShape)
		if len(boneRaw) < 4 || shape < 0 {
			continue
		}
		v := HitVolume{Bone: u32(boneRaw, 0)}
		fields := s.fields[shape]
		switch s.hashes[shape] {
		case hashSphere:
			v.A = vector(s.raw(fields, fieldCentre))
			v.B = v.A
		case hashCapsule:
			v.A, v.B = vector(s.raw(fields, fieldPointA)), vector(s.raw(fields, fieldPointB))
		case hashConvex:
			hull, ok := s.hullShape(shape, 0)
			if !ok {
				continue
			}
			v.Vertices, v.Planes = hull.Vertices, hull.Planes
		case hashMesh:
			mesh, ok := s.meshShape(shape, 0, anyCategory)
			if !ok {
				continue
			}
			v.Vertices = mesh.Vertices
			for _, r := range mesh.Records {
				v.Triangles = append(v.Triangles, [3]int32{r.A, r.B, r.C})
			}
		default:
			continue
		}
		v.Radius = float(s.raw(fields, fieldRadius))
		if holder := s.ref(wrapper, fieldHolder); holder >= 0 {
			if raw := s.raw(s.fields[holder], fieldRegion); len(raw) >= 8 {
				v.Region = stu.AssetGUID(s.data, fieldRegion, binary.LittleEndian.Uint64(raw))
			}
		}
		out = append(out, v)
	}
	return out, nil
}
