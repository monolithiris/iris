// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package decode

import (
	"openwatch/internal/bits"
	"openwatch/internal/game/script/codecs"
)

// reader is a bit reader that knows where the payload starts.
type reader struct {
	*bits.Reader
	base   int
	remote bool // an H = 0 frame's: a binding names its state by its place in the remote-sync nodes
}

func (r *reader) pos() int { return r.Pos() - r.base }

func wU32(r *reader) int { return int(r.WU32()) }

func signedU16(r *reader) int {
	negative := r.Bit()
	value := codecs.WU16(r.Reader)
	if negative {
		return -value
	}
	return value
}

// Count reads a count (0 / 10 / 110 / 111 + w_u16).
func Count(r *bits.Reader) int {
	if !r.Bit() {
		return 0
	}
	if !r.Bit() {
		return 1
	}
	if !r.Bit() {
		return 2
	}
	return codecs.WU16(r)
}

// Mask reads a mask over size entries.
func Mask(r *bits.Reader, size int) []int {
	var chosen []int
	if size <= 8 {
		for index := 0; index < size; index++ {
			if r.Bit() {
				chosen = append(chosen, index)
			}
		}
		return chosen
	}
	groups := ((size - 1) >> 3) + 1
	present := make([]bool, groups)
	for g := range present {
		present[g] = r.Bit()
	}
	for g := 0; g < groups; g++ {
		if present[g] {
			for index := 8 * g; index < min(size, 8*g+8); index++ {
				if r.Bit() {
					chosen = append(chosen, index)
				}
			}
		}
	}
	return chosen
}
