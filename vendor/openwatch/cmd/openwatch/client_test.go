// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"openwatch/internal/casc"
	"openwatch/internal/clientprofile"
	"openwatch/internal/jamhandshake"
	"openwatch/internal/launcher"
	"openwatch/internal/paths"
)

func TestRunClientStatusReportsReadyProfile(t *testing.T) {
	t.Cleanup(func() {
		_ = casc.SetManifestTable(nil)
		_ = jamhandshake.SetDefaultStateBlobKey(nil)
		launcher.SetDefaultIdentity(launcher.Identity{})
		launcher.SetDefaultRelayBuild(launcher.RelayBuildSpec{})
	})

	dir := t.TempDir()
	profilePath := filepath.Join(dir, clientprofile.FileName)
	prof := clientprofile.Profile{
		Version: clientprofile.FormatVersion,
		Identity: clientprofile.Identity{
			Size:   123456,
			SHA256: strings.Repeat("a", 64),
		},
		Relay: clientprofile.RelayBuild{
			TimeDateStamp: 0x65000001,
			SizeOfImage:   0xA000,
			CheckSum:      0x123456,
			StreamTable:   0x5200,
			SSLTable:      0x4200,
		},
		StateBlobKey:  strings.Repeat("b", 128),
		ManifestTable: strings.Repeat("c", 1024),
	}
	if err := clientprofile.Save(profilePath, prof); err != nil {
		t.Fatalf("Save: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := runClient([]string{"status", "--file", profilePath}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("status exited %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Client profile ready:") {
		t.Fatalf("unexpected stdout: %s", stdout.String())
	}

	loaded, err := ensureClientProfile("", paths.Paths{Local: dir})
	if err != nil {
		t.Fatalf("ensureClientProfile: %v", err)
	}
	if loaded.Identity.SHA256 != prof.Identity.SHA256 {
		t.Fatalf("loaded sha256 mismatch")
	}
	if !casc.HasManifestTable() || len(jamhandshake.DefaultStateBlobKey()) != jamhandshake.StateBlobKeySize {
		t.Fatalf("expected ensureClientProfile to apply profile to casc and jamhandshake")
	}
}
