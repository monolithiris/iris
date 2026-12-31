// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package zstd

import (
	"bytes"
	"io"
	"testing"
)

// EncodeRaw's frames read back through the decoder, empty, small and over one block.
func TestARawFrameReadsBack(t *testing.T) {
	for _, n := range []int{0, 5, maxRawBlock, 3*maxRawBlock + 7} {
		data := bytes.Repeat([]byte("rule(\"x\") {}\n"), n/13+1)[:n]
		got, err := io.ReadAll(NewReader(bytes.NewReader(EncodeRaw(data))))
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("%d bytes: read %d, %v", n, len(got), err)
		}
	}
}
