// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package casc

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"encoding/binary"
	"testing"
)

func TestTankCryptRequiresLoadedTableAndDecryptsSyntheticCMF(t *testing.T) {
	t.Cleanup(func() { _ = SetManifestTable(nil) })

	if err := SetManifestTable(nil); err != nil {
		t.Fatalf("clear table: %v", err)
	}
	if HasManifestTable() {
		t.Fatalf("expected HasManifestTable false after clear")
	}
	if err := SetManifestTable(make([]byte, 16)); err == nil {
		t.Fatalf("expected error for wrong table length")
	}

	// Build a deterministic synthetic 512-byte table (no proprietary bytes).
	table := make([]byte, ManifestTableSize)
	for i := range table {
		table[i] = byte((i*37 + 13) & 0xFF)
	}

	// Build a synthetic CMF body: 1 entry (index 1) + 2 records in strictly increasing GUID order.
	body := make([]byte, manifestEntry+2*manifestRecord)
	binary.LittleEndian.PutUint32(body[0:4], 1)
	binary.LittleEndian.PutUint64(body[manifestEntry:], 0x0400000000000010)
	binary.LittleEndian.PutUint32(body[manifestEntry+8:], 123)
	binary.LittleEndian.PutUint64(body[manifestEntry+manifestRecord:], 0x0400000000000020)
	binary.LittleEndian.PutUint32(body[manifestEntry+manifestRecord+8:], 456)
	pad := aes.BlockSize - len(body)%aes.BlockSize
	body = append(body, bytes.Repeat([]byte{byte(pad)}, pad)...)

	const (
		name  = "synthetic.cmf"
		build = 12345
	)
	key, iv := deriveManifestKeyIV("cmf", build, sha1.Sum([]byte(name)), table)
	blk, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("aes: %v", err)
	}
	enc := make([]byte, len(body))
	cipher.NewCBCEncrypter(blk, iv).CryptBlocks(enc, body)

	raw := make([]byte, manifestHeader+len(enc))
	binary.LittleEndian.PutUint32(raw[0:4], build)
	binary.LittleEndian.PutUint32(raw[32:36], 2)
	binary.LittleEndian.PutUint32(raw[40:44], 1)
	binary.LittleEndian.PutUint32(raw[44:48], encryptedCMF<<8|1)
	copy(raw[manifestHeader:], enc)

	if _, err := parseManifest(raw, name, build); err == nil {
		t.Fatalf("expected parseManifest to fail when no table is loaded")
	}

	wrong := make([]byte, ManifestTableSize)
	if VerifyCMFTable(raw, name, wrong) {
		t.Fatalf("expected VerifyCMFTable to reject wrong table")
	}
	if !VerifyCMFTable(raw, name, table) {
		t.Fatalf("expected VerifyCMFTable to accept matching synthetic table")
	}

	if err := SetManifestTable(table); err != nil {
		t.Fatalf("SetManifestTable: %v", err)
	}
	if !HasManifestTable() {
		t.Fatalf("expected HasManifestTable true")
	}
	m, err := parseManifest(raw, name, build)
	if err != nil {
		t.Fatalf("parseManifest: %v", err)
	}
	if got := m.All(); len(got) != 2 || got[0] != 0x0400000000000010 || got[1] != 0x0400000000000020 {
		t.Fatalf("unexpected manifest records: %x", got)
	}
}
