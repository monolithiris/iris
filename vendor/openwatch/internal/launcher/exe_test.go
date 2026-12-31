// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package launcher

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeSyntheticPE(magic uint16, totalSize int) []byte {
	const peOffset = 0x80
	minLen := peOffset + 26
	if totalSize < minLen {
		totalSize = minLen
	}
	buf := make([]byte, totalSize)
	buf[0], buf[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(buf[60:64], peOffset)
	buf[peOffset+0] = 'P'
	buf[peOffset+1] = 'E'
	binary.LittleEndian.PutUint16(buf[peOffset+24:peOffset+26], magic)
	return buf
}

func TestCheckExecutableValidatesPE64AndIdentity(t *testing.T) {
	dir := t.TempDir()

	nonPE := filepath.Join(dir, "notpe.exe")
	if err := os.WriteFile(nonPE, []byte("plain text file, not a PE"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckExecutable(nonPE, Identity{}); err == nil {
		t.Fatal("non-PE file passed CheckExecutable")
	}

	pe32 := filepath.Join(dir, "app32.exe")
	if err := os.WriteFile(pe32, makeSyntheticPE(0x10b, 256), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckExecutable(pe32, Identity{}); err == nil {
		t.Fatal("32-bit PE passed CheckExecutable")
	}

	raw64 := makeSyntheticPE(0x20b, 512)
	pe64 := filepath.Join(dir, "client.exe")
	if err := os.WriteFile(pe64, raw64, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckExecutable(pe64, Identity{}); err != nil {
		t.Fatalf("64-bit PE failed CheckExecutable with empty identity: %v", err)
	}

	sum := sha256.Sum256(raw64)
	want := Identity{Size: int64(len(raw64)), SHA256: hex.EncodeToString(sum[:])}
	if err := CheckExecutable(pe64, want); err != nil {
		t.Fatalf("64-bit PE failed matching identity: %v", err)
	}
	if err := CheckExecutable(pe64, Identity{Size: want.Size + 1, SHA256: want.SHA256}); err == nil {
		t.Fatal("size mismatch passed CheckExecutable")
	}
	if err := CheckExecutable(pe64, Identity{Size: want.Size, SHA256: strings.Repeat("0", 64)}); err == nil {
		t.Fatal("hash mismatch passed CheckExecutable")
	}
}

func TestDefaultIdentityRoundTrip(t *testing.T) {
	saved := DefaultIdentity()
	defer SetDefaultIdentity(saved)

	id := Identity{Size: 1024, SHA256: strings.Repeat("a", 64)}
	SetDefaultIdentity(id)
	if got := DefaultIdentity(); got != id {
		t.Fatalf("DefaultIdentity() = %+v, want %+v", got, id)
	}
}

func TestFindExecutableDirectoryAndRemembered(t *testing.T) {
	saved := DefaultIdentity()
	SetDefaultIdentity(Identity{})
	defer SetDefaultIdentity(saved)

	if _, err := FindExecutable("", ""); err == nil || err.Error() != "the client executable is not known yet: pass its path with --game" {
		t.Fatalf("unexpected empty error: %v", err)
	}

	root := t.TempDir()
	retail := filepath.Join(root, "_retail_")
	if err := os.MkdirAll(retail, 0o755); err != nil {
		t.Fatal(err)
	}
	// Helper executables must be ignored.
	for _, helper := range []string{"GameLauncher.exe", "CrashReporter.exe", "ErrorTool.exe", "EmbeddedBrowser.exe"} {
		if err := os.WriteFile(filepath.Join(retail, helper), makeSyntheticPE(0x20b, 2048), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := FindExecutable(root, ""); err == nil {
		t.Fatal("directory with only excluded helpers unexpectedly succeeded")
	}

	// Small candidate vs >10 MiB client executable: >10 MiB client must win.
	small := filepath.Join(retail, "tool.exe")
	if err := os.WriteFile(small, makeSyntheticPE(0x20b, 1024), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := FindExecutable(root, "")
	if err != nil || got != small {
		t.Fatalf("fallback small exe: got %q, %v", got, err)
	}

	big := filepath.Join(retail, "gameclient.exe")
	if err := os.WriteFile(big, makeSyntheticPE(0x20b, (10<<20)+512), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = FindExecutable(root, "")
	if err != nil || got != big {
		t.Fatalf(">10MiB exe: got %q, want %q, err %v", got, big, err)
	}

	remembered := filepath.Join(t.TempDir(), "game_path.txt")
	if err := Remember(remembered, big); err != nil {
		t.Fatal(err)
	}
	got, err = FindExecutable("", remembered)
	if err != nil || got != big {
		t.Fatalf("remembered exe: got %q, want %q, err %v", got, big, err)
	}
}
