// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package casc

import (
	"path/filepath"
	"testing"
)

func TestBuildKeyAndInstallPath(t *testing.T) {
	info, err := parseBuildInfo([]byte("Build Key!HEX:16|Active!DEC:1|Version!STRING:0\n" +
		"0123456789abcdef0123456789abcdef|1|1.0.0.0.1000\n"))
	if err != nil {
		t.Fatalf("parseBuildInfo: %v", err)
	}
	in := &Install{Info: info}
	if got := in.BuildKey(); got != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("BuildKey = %q, want 0123456789abcdef0123456789abcdef", got)
	}

	dir := t.TempDir()
	got, err := InstallPath(filepath.Join(dir, "sub", ".."))
	if err != nil {
		t.Fatalf("InstallPath: %v", err)
	}
	if got == "" {
		t.Fatalf("InstallPath returned empty path")
	}
}
