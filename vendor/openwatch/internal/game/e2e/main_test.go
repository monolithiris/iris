// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"os"
	"testing"
)

// TestMain switches the input recording off: test matches never end, so a recording's file would stay open and
// Windows could not remove the test's temporary folder. TestInputRecording turns it back on for itself.
func TestMain(m *testing.M) {
	os.Setenv("OW174_INPUT_RECORD", "off")
	os.Exit(m.Run())
}
