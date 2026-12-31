// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import "encoding/binary"

// The viewers an effect's components play for, as bits of the byte each component's header carries, after
// commit 76712d0a, whose reading this is. The client's reader of an effect file copies byte
// +0x52 of a component header's payload (the ECMP chunk) to the component's +0xA7, and ORs the components'
// complements into the effect's +0xD9. An effect instance's viewer is one bit: 1 when the scene node the
// effect is on carries 0x800400, 2 when it carries 0x1000800, else 4 (and 4 with no node), and the instance's update tests it
// against +0xD9. The Play-effect action sets 0x400 on its effect's node for an entity of the node's m_force1PViewedTargets
// list and 0x800 for one of m_forceLocalViewedTargets or when its entity passes,
// and a child takes 0x800000 / 0x1000000 from a parent with 0x800400 / 0x1000800; and
// sit beside the client's tests of its own player. So ViewOthers is the
// bit of a client for which the entity is not its own: HYPOTHESIS for "own", MEASURED over the install that the 56 effects
// played for ViewOwn alone pair with 55 played for ViewOwnWorld and ViewOthers alone (first person and the world's view).
const (
	ViewOwn      = 1 // the scene node carries 0x400 or 0x800000
	ViewOwnWorld = 2 // the scene node carries 0x800 or 0x1000000
	ViewOthers   = 4 // neither: another client's view
)

// effectComponent is the tag of an effect component's header chunk ('ECMP'), and componentViewers the place of its viewers' byte
// in the chunk's payload.
const (
	effectComponent  = 0x45434D50
	componentViewers = 0x52
)

// EffectViewers are the viewers any component of an effect file (a 003 asset) plays for: the OR of its components' viewer bytes.
// False for a file that is not a chunked file or has no component. The chunks are walked in file order, each header followed by
// its payload and then its children.
func EffectViewers(data []byte) (uint8, bool) {
	if len(data) < 16 || binary.LittleEndian.Uint32(data) != chunkMagic {
		return 0, false
	}
	size := min(int(binary.LittleEndian.Uint32(data[8:])), len(data))
	var viewers uint8
	components := 0
	for at := 16; at+16 <= size; {
		ident := binary.LittleEndian.Uint32(data[at:])
		length := int(int32(binary.LittleEndian.Uint32(data[at+8:])))
		if binary.LittleEndian.Uint16(data[at+12:]) != chunkTag || length < 0 {
			break
		}
		if ident == effectComponent && length > componentViewers && at+16+componentViewers < size {
			viewers |= data[at+16+componentViewers]
			components++
		}
		at += 16 + length
	}
	return viewers, components > 0
}
