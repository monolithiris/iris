// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package jamhandshake

import (
	"bytes"
	"encoding/hex"
	"errors"
	"testing"
)

func TestStateBlobKeyRequiresConfigurationAndSignsWithSyntheticKey(t *testing.T) {
	t.Cleanup(func() { _ = SetDefaultStateBlobKey(nil) })
	t.Setenv(StateBlobKeyEnv, "")

	if err := SetDefaultStateBlobKey(nil); err != nil {
		t.Fatalf("clear key: %v", err)
	}
	if _, err := BuildStateBlobWithKey(nil, 1, [4]byte{127, 0, 0, 1}, 13724); !errors.Is(err, ErrNoStateBlobKey) {
		t.Fatalf("expected ErrNoStateBlobKey, got %v", err)
	}
	if err := SetDefaultStateBlobKey([]byte("too-short")); err == nil {
		t.Fatalf("expected error for short key")
	}

	key := bytes.Repeat([]byte{0x5A}, StateBlobKeySize)
	blob, err := BuildStateBlobWithKey(key, 42, [4]byte{127, 0, 0, 1}, 13724)
	if err != nil {
		t.Fatalf("BuildStateBlobWithKey: %v", err)
	}
	if len(blob) != StateBlobSize {
		t.Fatalf("blob len = %d, want %d", len(blob), StateBlobSize)
	}

	if err := SetDefaultStateBlobKey(key); err != nil {
		t.Fatalf("SetDefaultStateBlobKey: %v", err)
	}
	if got := DefaultStateBlobKey(); !bytes.Equal(got, key) {
		t.Fatalf("DefaultStateBlobKey mismatch")
	}

	// Verify environment fallback works when in-memory default is unset.
	_ = SetDefaultStateBlobKey(nil)
	envKey := bytes.Repeat([]byte{0x3C}, StateBlobKeySize)
	t.Setenv(StateBlobKeyEnv, hex.EncodeToString(envKey))
	if got := DefaultStateBlobKey(); !bytes.Equal(got, envKey) {
		t.Fatalf("env fallback key mismatch")
	}
}
