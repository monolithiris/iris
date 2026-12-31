// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package reel

import (
	"bytes"
	"fmt"

	"openwatch/internal/bits"
)

// FileHead is fileHead, for the tests of package reel_test (which read reels with servertest, an importer of this package).
var FileHead = fileHead

// SameMadeBefore reports whether each frame's payload with its movement parts made before (madeFrames) is the payload with them
// made in place, and the payload madeFrames made, or put together from its pieces (framePieces), is that payload too, for the tests of package reel_test.
func SameMadeBefore(frames []Frame, view, body uint32) bool {
	made := madeFrames(frames, view, body, nil)
	for i, f := range frames {
		before, n1, err1 := framePayload(&bits.Writer{}, f, view, body, movementsOf(f))
		inPlace, n2, err2 := framePayload(&bits.Writer{}, f, view, body, nil)
		if !bytes.Equal(before, inPlace) || n1 != n2 || fmt.Sprint(err1) != fmt.Sprint(err2) {
			return false
		}
		if made[i].done && (!bytes.Equal(made[i].payload, inPlace) || made[i].count != n2 || fmt.Sprint(made[i].err) != fmt.Sprint(err2)) {
			return false
		}
		if p := made[i].pieces; p != nil {
			if put, n, err := p.payload(&bits.Writer{}); !bytes.Equal(put, inPlace) || n != n2 || fmt.Sprint(err) != fmt.Sprint(err2) {
				return false
			}
		}
	}
	return true
}
