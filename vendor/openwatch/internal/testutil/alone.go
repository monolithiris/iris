// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package testutil

import (
	"os"
	"testing"
)

const (
	// AloneEnv is set to 1 for a run in which the tests that call Alone have the machine to themselves.
	AloneEnv = "OPENWATCH_ALONE"
	// AloneSkip begins the skip message of such a test in any other run. The gate looks for it and runs those tests at the end.
	AloneSkip = "runs alone:"
)

// Alone skips a test that measures real time unless AloneEnv is 1: beside the tests of the other packages, which use every
// core, a slow result would say nothing about the code.
func Alone(t testing.TB) {
	t.Helper()
	if os.Getenv(AloneEnv) != "1" {
		t.Skipf("%s it measures real time; run it by name with %s=1 while nothing else runs", AloneSkip, AloneEnv)
	}
}
