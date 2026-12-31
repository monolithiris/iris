// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import (
	"errors"
	"testing"
)

func TestAChunkThatIsNotNavigationIsRefused(t *testing.T) {
	t.Parallel()
	for name, chunk := range map[string][]byte{
		"empty":   nil,
		"garbage": make([]byte, 64),
	} {
		if _, err := Parse(chunk); !errors.Is(err, ErrFormat) {
			t.Errorf("%s: error %v, want ErrFormat", name, err)
		}
	}
}

func TestAVoxelIsAQuarterMetreAcrossAndACellSixtyFourVoxels(t *testing.T) {
	t.Parallel()
	if CellXZ != 16 || CellY != 64*1433.0/4096 {
		t.Errorf("cell %v x %v", CellXZ, CellY)
	}
}
