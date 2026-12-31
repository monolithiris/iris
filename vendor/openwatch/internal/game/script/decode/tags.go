// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package decode

// The 4-bit tags of a tagged value. Tags 10 and 11 are not read.
const (
	tagBool      = 0  // 1 bit
	tagUint4     = 1  // an integer in 4 bits
	tagInt8      = 2  // a signed integer in 8 bits
	tagInt16     = 3  // a signed integer in 16 bits
	tagInt32     = 4  // a signed integer in 32 bits
	tagFloatU4   = 5  // a float from 4 bits
	tagFloatI8   = 6  // a float from a signed 8 bits
	tagHalf      = 7  // a float16
	tagFloat32   = 8  // a float32
	tagAsset     = 9  // a GUID: 16 high bits, then the rest as a variable width
	tagVec3      = 12 // a presence bit and a float32 for each of x, y and z
	tagEntity    = 13 // a presence bit and a 32-bit entity id
	tagHandle    = 14 // a state handle: kind, instance, state, extra
	tagComposite = 15 // a 3-bit sub-tag follows
)

// The 3-bit sub-tags of tagComposite.
const (
	subColor  = 1 // a colour, 32 bits
	subNull   = 3
	subString = 2 // bytes up to a 0
	subArray  = 6 // a size, then tagged values
)

// Widths of the fields of a tagged value.
const (
	tagBits    = 4
	subTagBits = 3
	kindBits   = 3 // the kind of a handle
)

// The 2-bit event codes of an instance's event list.
const (
	eventWithParam = 1 // a param follows the code: a 0 bit for none, else a WU16
	eventFinish    = 2 // the event ends its state
	eventEnd       = 3 // the end of the list
)

// A message payload's sender is a 0x80000000 id, or a 0xA0000000 id when its kind bit is set.
const (
	senderBase     = 0x80000000
	senderKindBase = 0xA0000000
)
