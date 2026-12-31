// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"encoding/binary"

	"openwatch/internal/game/stu/stuname"
)

// The visibility sets of a model (CODE, the 1.74 client), after commit a428c1e3 (props/looks.go). A
// model's MDLC chunk lists the ids of its visibility sets (a byte count at +78, the offset of the u32 ids at +88:
// copies them into the model's resource at +79 and +88). An instance of the model shows a mask of them: bit 63, and a bit for
// each id one of its sets names (the low 32 bits of the set's GUID). The sets are its model component's own (STUModelComponent
// m_enabledGeoSets, role model.component) when it lists any, else its look's (STUModelLook m_enabledGeoSets, role
// model.look: the model's default mask); an instance with neither shows bit 63 alone.
//
// Each entry of the model's physics list carries the sets it belongs to (the wrapper's m_geoSetFlags at +0x10, all ones by
// default). The breakable model's builder leaves out an entry of motion type 2 whose
// sets are not all ones and share no bit with the instance's mask: it makes no body of it. The class-0 builder (motion type 0,
// ) reads no such field. MEASURED by that commit: the Practice Range railings (definition 0x2600, model 0x1986, look
// 0x...1EEA with the one set 0x...0002) keep their rails and posts (sets all ones) and lose the two planks of bones 110 and 111
// (sets 0x4 and 0x8), where the client's hooks of the 2026-10-15 06:05 and 21:05 sessions flew.
const fieldPartSets = stuname.M_geoSetFlagsHash

// Everything is the mask of an instance whose sets are not known: every part is kept.
const Everything = ^uint64(0)

// visibleBase is the bit every instance's mask has.
const visibleBase = uint64(1) << 63

// LookSets gives the sets a placement of a definition shows, with the look its instance data names (0: none); known is false for
// a definition or a look the data does not have (graph.Store.LookSets, the graph data's "modelLooks").
type LookSets interface {
	LookSets(definition, look uint64) (sets []uint64, known bool)
}

// ModelSetIDs are the ids of a 00C model's visibility sets (its MDLC chunk), in the order the mask's bits name them.
func ModelSetIDs(data []byte) (ids []uint32, err error) {
	defer catch(&err)
	b := chunks(data)["MDLC"]
	if len(b) < 96 {
		return nil, nil
	}
	count := int(b[78])
	at := int(int64(binary.LittleEndian.Uint64(b[88:])))
	if count == 0 || at <= 0 {
		return nil, nil
	}
	for k := range count {
		ids = append(ids, u32(b, at+4*k))
	}
	return ids, nil
}

// VisibleMask is the mask of an instance of a model with those set ids that shows the sets named (their GUIDs).
func VisibleMask(modelIDs []uint32, sets []uint64) uint64 {
	mask := visibleBase
	for _, set := range sets {
		for i, id := range modelIDs {
			if id == uint32(set) && i < 63 {
				mask |= 1 << i
				break
			}
		}
	}
	return mask
}

// partVisible reports whether a list entry (its wrapper) of motion type 2 is made for an instance showing the mask.
func (s *structured) partVisible(wrapper int, visible uint64) bool {
	if visible == Everything || s.byteOf(s.fields[wrapper], fieldMotion, 0) != 2 {
		return true
	}
	raw := s.raw(s.fields[wrapper], fieldPartSets)
	if len(raw) < 8 {
		return true
	}
	sets := binary.LittleEndian.Uint64(raw)
	return sets == Everything || sets&visible != 0
}

// visibleMask is the mask a placement of the definition with that instance look shows of a model (its file); Everything when
// the sets are not known.
func (d *Data) visibleMask(definition, look uint64, model []byte) (uint64, error) {
	if d.Looks == nil {
		return Everything, nil
	}
	sets, known := d.Looks.LookSets(definition, look)
	if !known {
		return Everything, nil
	}
	ids, err := ModelSetIDs(model)
	if err != nil {
		return Everything, err
	}
	return VisibleMask(ids, sets), nil
}

// modelInstance is STUModelComponentInstanceData (role model.instance): a placeable's model component, its look (an asset
// reference at +8, the GUID in its second half) over the definition's.
const modelInstance = stuname.STUModelComponentInstanceDataHash

// lookOf is the look of the placeable whose body starts at body, 0 for none.
func lookOf(data []byte, body int) (out uint64) {
	defer func() {
		if recover() != nil {
			out = 0
		}
	}()
	for k, n := 0, int(u32(data, body+64)); k < n; k++ {
		entry := body + 112 + 8*k
		blob := entry + int(u32(data, entry+4))
		if blob+12 > len(data) || string(data[blob:blob+4]) != "DUTS" {
			continue
		}
		inst := blob + int(u32(data, blob+8))
		if inst+24 > len(data) || u32(data, inst) != modelInstance {
			continue
		}
		return u64at(data, inst+16)
	}
	return 0
}
