// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package props reads the physics props of a map: entity placeables the client makes itself whose models have
// physics shapes that stop the character mover. They are not in the map's collision chunk (0x11), which holds the
// map's static geometry with its model groups baked in (checked on the Practice Range: 905 model-group instances
// with mover shapes are in the chunk to 2 cm, the entity props are not).
//
// What they are (data, 1.74): fences and railings (Practice Range 2600: 137 of them), desks and chairs (04AB,
// 0572, 04D1 next to the Practice Range spawn), clip boxes (Eichenwalde 1612, only in the free-for-all modes) ...
// The client makes every entity placeable that has a client id (body +104) itself, with its definition's
// STUModelComponent model, and keeps one with an identifier (body +8) only when the game mode lists that
// identifier (STUGameMode m_mapLayerActivationIdentifiers, the rule of the pending list; Eichenwalde's clip boxes carry
// the free-for-all one). Placeables without a client id are the server's (spawn doors, the payload); we do not
// make them, so the client does not collide with them either. Client-only breakables (the STUModelComponent's
// m_breakableConfig with m_clientOnly = 1: gas bottles, small boxes, 119 definitions) are left out of the data:
// they are dynamic bodies, which the mover does not meet (below).
//
// A model's physics shapes are its STUModel m_collisionShapes list (MSTU chunk of the 00C model, an STUv2 blob): {shape,
// holder}. The holder's inline STUDominoFlags is the shape's mask, packed as the client packs it
// (bits of fields 0..12: 2, 8, 12, 7, 6, 5, 0, 9, 1, 3, 4, 10, 11; a field left out keeps its default, every field
// on but the sixth: 0x1FDF), which every mesh triangle also carries. A shape stops the mover when its mask has a
// team proxy bit (0x08, 0x10), as the static triangles do, and when the client makes it a static shape: the
// mover's filter meets only shapes of category 1, 0x80, 0x400
// or 0x1000. The client's builders pick a model's parts by the list entry's motion
// type (m_usage) and give each part a category from its holder (STUs with their class defaults, the field
// offsets as the builders read them):
//
//	0, STURigidBodyShape: made when m_bodyType != 0 (default 3); 0x800 with m_liquid
//	   (default 0), else 1 with m_server (default 1), else 0x100
//	2, STUBreakableShape: made when m_wholeBodyType != 0 (default 3); 0x80 (or 0x1000) with
//	   m_server (default 1), else 0x100
//	4, STURagdollShape: made when m_fullBodyType != 0 (default 3); 1 (or 0x1000) with
//	   m_server (default 0), else 0x100 (a dynamic body: office chairs on wheels, bottles, cones)
//
// Motion type 1 goes to another list, type 3 entries have no shape.
// Checked against the running client's own world: every prop shape of the Practice Range (762) has the category
// this rule gives. The client-only breakables are dynamic bodies too.
//
// A list entry names the model node it hangs on (m_boneID): bones STUModelJoint and hardpoints STUModelHardPoint
// {m_nameId id, m_parentNameId parent, m_position translation, m_rotation rotation}; a bone has no m_parentNameId, its
// parent is the skeleton chunk's (mskl), and its translation and rotation are local to that parent. The client puts a static shape
// in its body's frame with the node's place in the model applied to its geometry (the desk 04AB's hull hangs
// 1.62 m up on node 0x8B: the client's hull is there, the placeable's frame its body).
// Shapes: triangle meshes (with wing vertices as in chunk 0x11), convex polytopes (planes, centroid, half edges as
// in chunk 0x11), capsules and spheres; the physics engine (package contacts) takes them as they are, in the
// placeable's frame (rotation, translation) times its scale; only the ground probe sees capsules and spheres as
// 12-sided prisms around the segment. The same transform reproduces the chunk's baked model groups.
//
// The keys of the files (build 104319) are in data/collision_props_174.json; the geometry comes from the player's
// own game install, like the collision chunk.
package props

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"openwatch/internal/game/stu/stuname"
)

const (
	chunkMagic = 0xF123456F
	chunkTag   = 0xC65C
	// Mover is the team proxy categories.
	Mover = 0x18
	// Shots is the detailed hull the weapons' traces meet (collision.Shots).
	Shots       = 0x40
	defaultMask = 0x1FDF
	// Sides is the number of sides of the prisms that stand in for capsules and spheres.
	Sides = 12
)

// flagFields are the STUDominoFlags fields in order and flagBits the mask bit each one sets (packed as in the
// model meshes' triangles).
var (
	flagFields = [...]uint32{stuname.M_attachmentHash, stuname.M_debrisHash, stuname.M_platformHash, stuname.M_breakableHash, stuname.M_projectileHash, stuname.M_pusherHash, stuname.M_sceneHash,
		stuname.M_sightlineHash, stuname.M_spectatorHash, stuname.M_team0ProxyHash, stuname.M_team1ProxyHash, stuname.M_turretHash, stuname.M_waterHash}
	// The first and the seventh field give bits 2 and 0, not 0 and 2: measured by the source against the running client's physics bodies
	// (docs/MAP-OBJECTS.md, "What the client builds for a model"): a hull with field 0 off and field 6 on has mask ...1 on the client (0x039b), not ...4 (0x039e). It was not seen before
	// because every shape checked had both fields on or both off.
	flagBits = [...]int{2, 8, 12, 7, 6, 5, 0, 9, 1, 3, 4, 10, 11}
)

const (
	fieldShapes, fieldShape, fieldHolder, fieldFlags   = stuname.M_collisionShapesHash, stuname.M_geometryHash, stuname.M_shapeDataHash, stuname.M_collideWithHash
	hashMesh, hashConvex, hashCapsule, hashSphere      = stuname.STUMeshGeometryHash, stuname.STUPolytopeGeometryHash, stuname.STUCapsuleGeometryHash, stuname.STUSphereGeometryHash
	fieldVertices, fieldTriangles, fieldNodes          = stuname.M_verticesHash, stuname.M_trianglesHash, stuname.M_nodes_9B2111C5Hash
	fieldHalfEdges, fieldFaces                         = stuname.M_subEdgesHash, stuname.M_faceSubEdgesHash
	fieldPointA, fieldPointB, fieldCentre, fieldRadius = stuname.M_point1Hash, stuname.M_point2Hash, stuname.M_pointHash, stuname.M_radiusHash
	fieldPlanes, fieldCentroid                         = stuname.M_planesHash, stuname.M_centroidHash
	fieldMotion, fieldNode                             = stuname.M_usageHash, stuname.M_boneIDHash // the list entry's motion type and node number
	fieldNodeID, fieldParent                           = stuname.M_nameIdHash, stuname.M_parentNameIdHash
	fieldTranslation, fieldRotation                    = stuname.M_positionHash, stuname.M_rotationHash
	fieldStatic, fieldSensor                           = stuname.M_serverHash, stuname.M_liquidHash
	classBone, classHardpoint                          = stuname.STUModelJointHash, stuname.STUModelHardPointHash
)

// builder is, by motion type: the holder class its builder reads, the holder's enum that makes the part (0: none,
// default 3), m_server's default in that class.
type builder struct {
	class       uint32
	made        uint32
	staticValue byte
}

var builders = map[byte]builder{
	0: {stuname.STURigidBodyShapeHash, stuname.M_bodyTypeHash, 1},
	2: {stuname.STUBreakableShapeHash, stuname.M_wholeBodyTypeHash, 1},
	4: {stuname.STURagdollShapeHash, stuname.M_fullBodyTypeHash, 0},
}

// ErrProps is the error of data that is not what a model or a map file should hold.
var ErrProps = errors.New("props: bad data")

type propError struct{ msg string }

func fail(format string, args ...any) { panic(propError{fmt.Sprintf(format, args...)}) }

// catch turns the panics of the readers into an error.
func catch(err *error) {
	if r := recover(); r != nil {
		switch e := r.(type) {
		case propError:
			*err = fmt.Errorf("%w: %s", ErrProps, e.msg)
		case runtimeError:
			*err = fmt.Errorf("%w: %v", ErrProps, e)
		default:
			panic(r)
		}
	}
}

// runtimeError is what an out-of-range slice panics with.
type runtimeError interface {
	error
	RuntimeError()
}

// Vec is three float32 lanes.
type Vec = [3]float32

// Quat is a quaternion (x, y, z, w).
type Quat = [4]float32

// Data is the keys of the props files (data/collision_props_174.json).
type Data struct {
	Maps   map[string]FileKey  `json:"maps"`
	Defs   map[string]string   `json:"defs"`
	Models map[string]FileKey  `json:"models"`
	Modes  map[string][]string `json:"modes"`
	// Looks are the visibility sets the placements show (looks.go, from the graph data); nil keeps every part.
	Looks LookSets `json:"-"`
}

// FileKey names a file in the game's storage.
type FileKey struct {
	EKey string `json:"ekey"`
	CKey string `json:"ckey"`
}

// LoadData reads the keys; a missing file means no props.
func LoadData(path string) (*Data, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &Data{}, nil
	}
	if err != nil {
		return nil, err
	}
	var d Data
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("props: %s: %w", path, err)
	}
	return &d, nil
}

// ModelKey is the file key of the model of a definition the maps' props use.
func (d *Data) ModelKey(definition uint64) (FileKey, bool) {
	if d == nil {
		return FileKey{}, false
	}
	key, ok := d.Models[d.Defs[fmt.Sprintf("0x%016X", definition)]]
	return key, ok
}

// ModeIdentifiers are the placeable identifiers a game mode keeps, sorted.
func (d *Data) ModeIdentifiers(mode uint64, has bool) []uint64 {
	if !has {
		return nil
	}
	var out []uint64
	for _, item := range d.Modes[fmt.Sprintf("0x%016X", mode)] {
		if n, err := strconv.ParseUint(strings.TrimPrefix(item, "0x"), 16, 64); err == nil {
			out = append(out, n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
