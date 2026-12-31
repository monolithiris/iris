// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"

	"openwatch/internal/game/stu/stuname"
)

// chunks is the top-level chunks of a chunked file (teChunkedData: 00C models): tag -> payload.
func chunks(data []byte) map[string][]byte {
	if len(data) < 16 || binary.LittleEndian.Uint32(data) != chunkMagic {
		fail("not a chunked file")
	}
	size := int(binary.LittleEndian.Uint32(data[8:]))
	out := map[string][]byte{}
	position := 16
	for position+16 <= min(size, len(data)) {
		ident := binary.LittleEndian.Uint32(data[position:])
		serialized := int(int32(binary.LittleEndian.Uint32(data[position+4:])))
		length := int(int32(binary.LittleEndian.Uint32(data[position+8:])))
		tag := binary.LittleEndian.Uint16(data[position+12:])
		if tag != chunkTag {
			break
		}
		name := string([]byte{byte(ident >> 24), byte(ident >> 16), byte(ident >> 8), byte(ident)})
		if _, seen := out[name]; !seen {
			out[name] = clip(data, position+16, position+16+length)
		}
		position += 16 + max(serialized, length)
	}
	return out
}

// clip is data[from:to] as Python slices it: out-of-range ends are cut.
func clip(data []byte, from, to int) []byte {
	if from < 0 || from > len(data) {
		return nil
	}
	return data[from:min(max(to, from), len(data))]
}

func i32(b []byte, at int) int {
	if at < 0 || at+4 > len(b) {
		fail("read past the data")
	}
	return int(int32(binary.LittleEndian.Uint32(b[at:])))
}

func u32(b []byte, at int) uint32 {
	if at < 0 || at+4 > len(b) {
		fail("read past the data")
	}
	return binary.LittleEndian.Uint32(b[at:])
}

func f32at(b []byte, at int) float32 { return math.Float32frombits(u32(b, at)) }

type place struct{ at, size int }

// fieldMap is an instance's fields: field hash -> where in the body.
type fieldMap map[uint32]place

// structured is an STUv2 blob, as much of it as the shapes need: each instance's type hash and where its fields
// are. Header: bags {i32 count, i32 offset} of instance infos (16 B: hash, ..., size), inline types and field bags
// (each a bag of {hash, size}), then i32 dynamic data size and offset, i32 data offset. An instance in the data:
// i32 field bag, then each field of the bag (a size of 0 means an i32 size first). Embedded instances are i32
// indexes, arrays an i32 offset into the dynamic data {i32 count, u32, i64 start}.
type structured struct {
	data    []byte
	hashes  []uint32
	bags    [][][2]int // per bag: {field hash, size}
	dynamic []byte
	body    []byte
	fields  []fieldMap
}

func newStructured(data []byte) *structured {
	s := &structured{data: data}
	infos := s.bag(0, 16)
	sizes := make([]int, len(infos))
	for k, at := range infos {
		s.hashes = append(s.hashes, u32(data, at))
		sizes[k] = i32(data, at+12)
	}
	for _, at := range s.bag(16, 8) {
		var bag [][2]int
		for _, inner := range s.bag(at, 8) {
			bag = append(bag, [2]int{int(u32(data, inner)), i32(data, inner+4)})
		}
		s.bags = append(s.bags, bag)
	}
	dynamicSize, dynamicAt, bodyAt := i32(data, 24), i32(data, 28), i32(data, 32)
	if dynamicSize > 0 {
		s.dynamic = clip(data, dynamicAt, dynamicAt+dynamicSize)
	}
	s.body = clip(data, bodyAt, len(data))
	position := 0
	for _, size := range sizes {
		s.fields = append(s.fields, s.fieldsAt(position))
		position += size
	}
	return s
}

func (s *structured) bag(at, stride int) []int {
	count, offset := i32(s.data, at), i32(s.data, at+4)
	if count < 0 || offset < 0 || offset+stride*count > len(s.data) {
		fail("bad structured data")
	}
	out := make([]int, count)
	for k := range out {
		out[k] = offset + stride*k
	}
	return out
}

func (s *structured) fieldsAt(position int) fieldMap {
	found := fieldMap{}
	bag := i32(s.body, position)
	position += 4
	if bag < 0 || bag >= len(s.bags) {
		return found
	}
	for _, f := range s.bags[bag] {
		size := f[1]
		if size == 0 {
			size = i32(s.body, position)
			position += 4
		}
		found[uint32(f[0])] = place{position, size}
		position += size
	}
	return found
}

// raw is a field's bytes, or nil when the instance has none.
func (s *structured) raw(fields fieldMap, field uint32) []byte {
	p, ok := fields[field]
	if !ok {
		return nil
	}
	return clip(s.body, p.at, p.at+p.size)
}

// ref is the instance a field points to, -1 when it points nowhere.
func (s *structured) ref(instance int, field uint32) int {
	value := s.raw(s.fields[instance], field)
	if len(value) < 4 {
		return -1
	}
	index := i32(value, 0)
	if index >= 0 && index < len(s.hashes) {
		return index
	}
	return -1
}

// array is the elements of an array field, each stride bytes.
func (s *structured) array(instance int, field uint32, stride int) [][]byte {
	value := s.raw(s.fields[instance], field)
	if len(value) < 4 {
		return nil
	}
	offset := i32(value, 0)
	if offset < 0 || offset+16 > len(s.dynamic) {
		return nil
	}
	count := i32(s.dynamic, offset)
	start := int(int64(binary.LittleEndian.Uint64(s.dynamic[offset+8:])))
	var out [][]byte
	for k := 0; k < max(0, count); k++ {
		out = append(out, clip(s.dynamic, start+stride*k, start+stride*(k+1)))
	}
	return out
}

// inline is the fields of an instance embedded in a field, nil when the field is not there.
func (s *structured) inline(instance int, field uint32) (fieldMap, bool) {
	p, ok := s.fields[instance][field]
	if !ok {
		return nil, false
	}
	return s.fieldsAt(p.at), true
}

func vector(raw []byte) Vec {
	if len(raw) >= 12 {
		return Vec{f32at(raw, 0), f32at(raw, 4), f32at(raw, 8)}
	}
	return Vec{}
}

func float(raw []byte) float32 {
	if len(raw) >= 4 {
		return f32at(raw, 0)
	}
	return 0
}

func (s *structured) mask(holder int) int {
	var flags fieldMap
	has := false
	if holder >= 0 {
		flags, has = s.inline(holder, fieldFlags)
	}
	mask := defaultMask
	for k, field := range flagFields {
		var value []byte
		if has {
			value = s.raw(flags, field)
		}
		if len(value) > 0 {
			if value[0] != 0 {
				mask |= 1 << flagBits[k]
			} else {
				mask &^= 1 << flagBits[k]
			}
		}
	}
	return mask
}

func (s *structured) byteOf(fields fieldMap, field uint32, def byte) byte {
	if raw := s.raw(fields, field); len(raw) > 0 {
		return raw[0]
	}
	return def
}

// staticPart is whether the client makes a model's list entry a static shape (category 1, 0x80 or 0x1000), the
// only ones the character mover meets (see the package notes).
func (s *structured) staticPart(wrapper, holder int) bool {
	motion := s.byteOf(s.fields[wrapper], fieldMotion, 0)
	b, ok := builders[motion]
	if !ok || holder < 0 || s.hashes[holder] != b.class {
		return false
	}
	fields := s.fields[holder]
	if s.byteOf(fields, b.made, 3) == 0 || s.byteOf(fields, fieldStatic, b.staticValue) == 0 {
		return false
	}
	return !(b.class == stuname.STURigidBodyShapeHash && s.byteOf(fields, fieldSensor, 0) != 0)
}

// The body types of STUBodyType (STUBreakableShape's m_wholeBodyType and m_brokenBodyType).
const (
	bodyDynamic   = 1
	bodyKinematic = 2
	bodyStatic    = 3
)

// remainsBroken is whether a breakable part keeps a body the mover meets where it stood once its zone breaks. The client builds
// the parts of a broken zone again, none of m_brokenBodyType 0, with category 0x80 for a STATIC body and 0x1000 for a
// KINEMATIC one, else 0x100, which the mover's filter leaves out, as it does every part whose m_server is 0.
// Only a STATIC part stays where it stood: a KINEMATIC one is moved by its animation (Storm Rising's arrival gates 0x2F73 swing
// open), so standing it in place would wall the opening the clients show. INFERRED: the type it tests there (+0x69 of the
// model's zone records) is the parts' m_brokenBodyType (default DYNAMIC).
func (s *structured) remainsBroken(wrapper int) bool {
	holder := s.ref(wrapper, fieldHolder)
	if holder < 0 || s.hashes[holder] != stuname.STUBreakableShapeHash || s.byteOf(s.fields[wrapper], fieldMotion, 0) != 2 {
		return false
	}
	fields := s.fields[holder]
	broken := s.byteOf(fields, stuname.M_brokenBodyTypeHash, bodyDynamic)
	return broken == bodyStatic && s.byteOf(fields, fieldStatic, 1) != 0
}

// partKind is how the builders take a list entry (staticPart's reading): "" a static part, "unmade" when its builder's enum is
// 0, "dynamic" when m_server is 0 (category 0x100), else "other <holder class> <motion>" (a holder no static builder reads).
func (s *structured) partKind(wrapper int) string {
	holder := s.ref(wrapper, fieldHolder)
	motion := s.byteOf(s.fields[wrapper], fieldMotion, 0)
	b, ok := builders[motion]
	if !ok || holder < 0 || s.hashes[holder] != b.class {
		class := uint32(0)
		if holder >= 0 {
			class = s.hashes[holder]
		}
		return fmt.Sprintf("other %08X %d", class, motion)
	}
	fields := s.fields[holder]
	switch {
	case s.byteOf(fields, b.made, 3) == 0:
		return "unmade"
	case s.byteOf(fields, fieldStatic, b.staticValue) == 0:
		return "dynamic"
	case b.class == stuname.STURigidBodyShapeHash && s.byteOf(fields, fieldSensor, 0) != 0:
		return "sensor"
	}
	return ""
}

// node is a model node: translation, rotation (xyzw) and parent.
type node struct {
	t         Vec
	q         Quat
	parent    uint32
	hasParent bool
}

// nodes are the model's nodes by number. A bone's parent is not in its MSTU record (STUModelJoint holds m_parentBone, a
// reference, and no m_parentNameId): the bones are the skeleton chunk's (skel, mskl; nil for a model without one), each with
// its place local to its parent there, and a bone the MSTU chunk lacks is a link of the chains too. CODE: the client's
// ragdoll-part builder finds a part's m_boneID among the skeleton chunk's bone ids (ids at
// +48) and puts the body at that bone's entry of the instance's pose array (+0x28 of the model's +0x6F0; rotation +0, scale
// +16, translation +32) turned and moved by the object's frame, with no parent applied there; copies a bone's entry
// of that array beside its entry of the skeleton's model-space bind pose (+24) and subtracts the one from the other,
// so the array is in the model's frame too. INFERRED: that the array is the chained pose (its writer was not read). The
// skeleton's locals agree with the MSTU ones on 10,218 of the install's 10,223 bones. Eichenwalde's castle gate 0x16B8 has
// bones 140 and 141 with no translation under the leaves 106 and 105, so the body-only hulls on them swing open with the
// leaves; read as roots they stood in the open gateway.
func (s *structured) nodes(skel []byte) map[uint32]node {
	bones := readBindPose(skel)
	out := map[uint32]node{}
	var points map[uint32]node
	for instance, kind := range s.hashes {
		if kind != classBone && kind != classHardpoint {
			continue
		}
		fields := s.fields[instance]
		ident := s.raw(fields, fieldNodeID)
		if len(ident) < 4 {
			continue
		}
		n := node{t: vector(s.raw(fields, fieldTranslation)), q: Quat{0, 0, 0, 1}}
		if rot := s.raw(fields, fieldRotation); len(rot) >= 16 {
			n.q = Quat{f32at(rot, 0), f32at(rot, 4), f32at(rot, 8), f32at(rot, 12)}
		}
		if parent := s.raw(fields, fieldParent); len(parent) >= 4 {
			n.parent, n.hasParent = u32(parent, 0), true
		}
		if b, ok := bones[BoneKind<<48|uint64(u32(ident, 0))]; ok && kind == classBone {
			n = node{t: b.T, q: b.Q, parent: uint32(b.Parent), hasParent: b.HasParent}
		}
		if kind == classHardpoint {
			if points == nil {
				points = map[uint32]node{}
			}
			points[u32(ident, 0)] = n
			continue
		}
		out[u32(ident, 0)] = n
	}
	// The skeleton's bones that hold no part are links of the chains too (a part's bone under a bone the MSTU chunk lacks).
	for id, b := range bones {
		if _, ok := out[uint32(id)]; !ok {
			out[uint32(id)] = node{t: b.T, q: b.Q, parent: uint32(b.Parent), hasParent: b.HasParent}
		}
	}
	// A number names a bone before a hard point: every parent is a bone, and every physics part of the install hangs on a bone
	// (none on a hard point alone; 188 on a number that is both, as on 0x20F). A hard point whose number a bone has is kept
	// under hardpointKey.
	for number, n := range points {
		if _, ok := out[number]; ok {
			number = hardpointKey(number)
		}
		out[number] = n
	}
	return out
}

// hardpointKey is the key of a hard point in a node table whose number a bone has too.
func hardpointKey(number uint32) uint32 { return number | 1<<31 }

// An idle animation's bones (the mean of each position track and of each rotation track, graph.Store.IdlePose) go on the model's nodes (posedNode). The client
// plays two kinds of idle animation. One stores offsets from the bind pose (the cars of Hollywood: bone 2 of 0x2B1B moves by -0.3285 m, the other keys are
// millimetres and its rotations are the identity): the position offsets are added to the bones' local translations and the rotations left alone. The other
// stores the bones' own local translations and rotations (the Volskaya trucks, 0x2B07: bone 2 has the key 2.126 and the bind translation 2.120; the
// single-frame 0x2B6C of the 0xF4D vehicle sets a whole pose, with bone 106 turned by +127 degrees where the bind pose has -23): they replace the bind
// values, and added to the bind pose they would put the bodies a whole bone height too far, 2.1 m for the trucks. The kind is a property of the animation, so
// it is judged over all its bones: it stores positions when its keys are nearer the bind translations than zero. The client's bodies agree with this on
// every animated vehicle of Hollywood and Volskaya (measured by the source on the running client: docs/MAP-OBJECTS.md, "What the client builds for a model").
// A pose marked Stored is of the second kind without being judged, and all the poses given with it are then too.
//
// posesStored is whether poses are the second kind above (the bones' own translations), bind giving a node's bind translation.
func posesStored(bind func(uint32) (Vec, bool), poses map[uint32]BonePose) bool {
	var toBind, toZero float64
	for number, p := range poses {
		t, ok := bind(number)
		if !ok || !p.HasPosition {
			continue
		}
		for k := range p.Position {
			d := float64(p.Position[k] - t[k])
			toBind += d * d
			toZero += float64(p.Position[k]) * float64(p.Position[k])
		}
	}
	stored := toBind < toZero
	for _, p := range poses {
		stored = stored || p.Stored
	}
	return stored
}

// posedNode is a node with its bone's pose put on it, as pose puts it.
func posedNode(n node, p BonePose, stored bool) node {
	switch {
	case stored:
		if p.HasPosition {
			n.t = p.Position
		}
		if p.HasRotation {
			n.q = p.Rotation
		}
	case p.HasPosition:
		n.t = Vec{n.t[0] + p.Position[0], n.t[1] + p.Position[1], n.t[2] + p.Position[2]}
	}
	return n
}

// rotate32 is v turned by the quaternion q in float32: v + 2 q x (w v + q x v). The cross products are computed in
// double and rounded once (float32 products are exact in a double).
func rotate32(q Quat, v Vec) Vec {
	x, y, z, w := q[0], q[1], q[2], q[3]
	vx, vy, vz := v[0], v[1], v[2]
	cross := func(a0, a1, b0, b1 float32) float32 {
		return float32(float64(float64(a0)*float64(b0)) - float64(float64(a1)*float64(b1)))
	}
	cx, cy, cz := cross(y, z, vz, vy), cross(z, x, vx, vz), cross(x, y, vy, vx)
	ux, uy, uz := float32(w*vx)+cx, float32(w*vy)+cy, float32(w*vz)+cz
	tx, ty, tz := cross(y, z, uz, uy), cross(z, x, ux, uz), cross(x, y, uy, ux)
	return Vec{vx + (tx + tx), vy + (ty + ty), vz + (tz + tz)}
}

// Frame is a node's place in the model: translation and rotation.
type Frame struct {
	T Vec
	Q Quat
}

// nodeFrame is the translation and rotation of a node in the model's frame, its parents applied; false for the
// root (no translation, no turn).
func nodeFrame(table map[uint32]node, number uint32, hasNumber bool) (Frame, bool) {
	return nodeFrameBy(func(number uint32) (node, bool) { n, ok := table[number]; return n, ok }, number, hasNumber)
}

// nodeFrameBy is nodeFrame with the nodes read one at a time (posedRig.node).
func nodeFrameBy(table func(uint32) (node, bool), number uint32, hasNumber bool) (Frame, bool) {
	translation, rotation := Vec{}, Quat{0, 0, 0, 1}
	var room [32]uint32 // the chain walked so far, to stop at a loop: a chain is a few nodes deep
	seen := room[:0]
	for hasNumber {
		n, ok := table(number)
		if !ok || slices.Contains(seen, number) {
			break
		}
		seen = append(seen, number)
		turned := rotate32(n.q, translation)
		translation = Vec{turned[0] + n.t[0], turned[1] + n.t[1], turned[2] + n.t[2]}
		x1, y1, z1, w1 := float64(n.q[0]), float64(n.q[1]), float64(n.q[2]), float64(n.q[3])
		x2, y2, z2, w2 := float64(rotation[0]), float64(rotation[1]), float64(rotation[2]), float64(rotation[3])
		// These are computed in double and rounded once: the products are wrapped so nothing fuses.
		rotation = Quat{
			float32(float64(w1*x2) + float64(x1*w2) + float64(y1*z2) - float64(z1*y2)),
			float32(float64(w1*y2) - float64(x1*z2) + float64(y1*w2) + float64(z1*x2)),
			float32(float64(w1*z2) + float64(x1*y2) - float64(y1*x2) + float64(z1*w2)),
			float32(float64(w1*w2) - float64(x1*x2) - float64(y1*y2) - float64(z1*z2)),
		}
		number, hasNumber = n.parent, n.hasParent
	}
	if rotation == (Quat{0, 0, 0, 1}) && math.Abs(float64(translation[0])) < 1e-12 &&
		math.Abs(float64(translation[1])) < 1e-12 && math.Abs(float64(translation[2])) < 1e-12 {
		return Frame{}, false
	}
	return Frame{translation, rotation}, true
}

func moved(p Vec, f Frame) Vec {
	r := rotate32(f.Q, p)
	return Vec{r[0] + f.T[0], r[1] + f.T[1], r[2] + f.T[2]}
}

// The breakable model: an STUBreakable instance in the model's structured data
// makes it breakable, and each damage zone (STUDamageZone) has a health (m_hitPoints) and a damage level (m_damageClass), both
// int16. CODE: the breakable model's builder copies a zone's +0x72 (m_hitPoints) into its zone record's health words +0x28 and
// +0x2A and its +0x70 (m_damageClass) into the record's level +0x2C.
const (
	hashBreakable   = stuname.STUBreakableHash
	HashZone        = stuname.STUDamageZoneHash
	FieldZoneHealth = stuname.M_hitPointsHash
	FieldZoneLevel  = stuname.M_damageClassHash
)

// Zone is a damage zone of a breakable model: its health, and the damage level a blast or shot must reach to take it.
type Zone struct {
	Health, Level int
}

// ModelZones are the damage zones of a 00C model; ok is false for a model that is not breakable. A zone that leaves a field
// out holds the zone class's default for it (defaults, the schema's initializers: the instance the client loads is
// constructed with them).
func ModelZones(data []byte, defaults Zone) (zones []Zone, ok bool, err error) {
	defer catch(&err)
	payload := chunks(data)["MSTU"]
	if len(payload) < 16 {
		return nil, false, nil
	}
	offset, size := int(int64(binary.LittleEndian.Uint64(payload))), int(int64(binary.LittleEndian.Uint64(payload[8:])))
	s := newStructured(clip(payload, offset, offset+size))
	for k, hash := range s.hashes {
		switch hash {
		case hashBreakable:
			ok = true
		case HashZone:
			z := defaults
			if raw := s.raw(s.fields[k], FieldZoneHealth); len(raw) >= 2 {
				z.Health = int(int16(binary.LittleEndian.Uint16(raw)))
			}
			if raw := s.raw(s.fields[k], FieldZoneLevel); len(raw) >= 2 {
				z.Level = int(int16(binary.LittleEndian.Uint16(raw)))
			}
			zones = append(zones, z)
		}
	}
	return zones, ok, nil
}

// ModelNodeFrames are the frames of the nodes the physics parts of a 00C model hang on, by node number: the bind pose with an animation's positions
// put on the bones' translations (as ModelShapesPosed does). The client keeps a hero standing on such a part in the frame of that node
// (the parent's sub-index), not in the entity's own.
func ModelNodeFrames(data []byte, poses map[uint32]BonePose) (map[uint32]Frame, error) {
	rig, err := ModelRig(data, 0)
	if err != nil {
		return nil, err
	}
	return rig.NodeFrames(poses), nil
}

// Point is a point of the frame's space in its parent's: v turned by Q, then moved by T.
func (f Frame) Point(v Vec) Vec {
	r := rotate32(f.Q, v)
	return Vec{f.T[0] + r[0], f.T[1] + r[1], f.T[2] + r[2]}
}

// ModelHardPoints are the frames of a 00C model's hard points (STUModelHardPoint) in the model's bind pose, its parents applied, by
// the hard point's 03C index (the low half of m_nameId: 0x0DC0000000000029 is 0x29), as the graphs name them
// (STUConfigVarHardPoint). Retribution's vehicles seat their passengers at theirs (docs/RETRIBUTION.md, round 44).
func ModelHardPoints(data []byte) (out map[uint32]Frame, err error) {
	defer catch(&err)
	payload := chunks(data)["MSTU"]
	if len(payload) < 16 {
		return nil, nil
	}
	offset, size := int(int64(binary.LittleEndian.Uint64(payload))), int(int64(binary.LittleEndian.Uint64(payload[8:])))
	s := newStructured(clip(payload, offset, offset+size))
	table := s.nodes(chunks(data)["mskl"])
	out = map[uint32]Frame{}
	for instance, kind := range s.hashes {
		if ident := s.raw(s.fields[instance], fieldNodeID); kind == classHardpoint && len(ident) >= 4 {
			number := u32(ident, 0)
			key := number
			if _, ok := table[hardpointKey(number)]; ok {
				key = hardpointKey(number)
			}
			frame, _ := nodeFrame(table, key, true)
			out[number] = frame
		}
	}
	return out, nil
}
