// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stockcheck

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
)

// Catches: a 20300 message with a non-zero content key at +0x4B4 or a game struct index list longer than 32 entries.
func TestCheckWorldSetupRefusesKeyAndLongIndexList(t *testing.T) {
	zeros := make([]any, 32)
	for i := range zeros {
		zeros[i] = uint64(0)
	}
	if err := CheckWorldSetup(jamcodec.Message{"+0x4A8": uint64(guidname.MapKingsRow), "+0x4B4": zeros}); err != nil {
		t.Fatalf("KR golden shape refused: %v", err)
	}
	if err := CheckWorldSetup(jamcodec.Message{"+0x4A8": uint64(guidname.MapKingsRow)}); err != nil {
		t.Fatalf("absent key refused: %v", err)
	}
	key := append([]any(nil), zeros...)
	key[5] = uint64(7)
	if CheckWorldSetup(jamcodec.Message{"+0x4B4": key}) == nil {
		t.Fatal("non-zero content key passed")
	}
	if CheckWorldSetup(jamcodec.Message{"+0x4B4": zeros[:31]}) == nil {
		t.Fatal("31-byte key passed")
	}
	long := make([]any, 33)
	if CheckWorldSetup(jamcodec.Message{"+0x80": jamcodec.Message{"+0x48": long}}) == nil {
		t.Fatal("33 indexes passed")
	}
	if err := CheckWorldSetup(jamcodec.Message{"+0x80": jamcodec.Message{"+0x48": long[:32]}}); err != nil {
		t.Fatalf("32 indexes refused: %v", err)
	}
}
