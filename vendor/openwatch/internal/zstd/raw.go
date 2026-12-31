// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package zstd

import "encoding/binary"

// maxRawBlock is the most bytes one raw block holds (RFC 8878 3.1.1.2: Block_Maximum_Size, 128 KB).
const maxRawBlock = 128 << 10

// EncodeRaw is data as a zstd frame of raw (stored) blocks: a valid frame any decoder reads, not compressed. A frame header
// with the content size (8 bytes) and no checksum, then blocks of at most 128 KB, the last one marked.
// shortcut: no compression (the text grows by 3 bytes per 128 KB); write real blocks if a reader limits the size.
func EncodeRaw(data []byte) []byte {
	out := []byte{0x28, 0xB5, 0x2F, 0xFD, 0xE0} // magic; descriptor: 8-byte content size, single segment
	out = binary.LittleEndian.AppendUint64(out, uint64(len(data)))
	for first := true; first || len(data) > 0; first = false {
		n := min(len(data), maxRawBlock)
		header := uint32(n) << 3 // block type 0 (raw)
		if n == len(data) {
			header |= 1 // last block
		}
		out = append(out, byte(header), byte(header>>8), byte(header>>16))
		out = append(out, data[:n]...)
		data = data[n:]
	}
	return out
}
