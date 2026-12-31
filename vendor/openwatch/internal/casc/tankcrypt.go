// SPDX-FileCopyrightText: Copyright (c) 2020 overtools
// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: MIT AND LicenseRef-OpenWatch-Snapshot-1.0

// Read-only decryption of local content manifests (CMF) and resource graphs (TRG) using AES-256-CBC.
// OpenWatch ships zero proprietary key tables; the 512-byte manifest table is loaded at runtime from the
// user's own local client profile (prepared read-only from the user's local installation).

package casc

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"encoding/binary"
	"sync"
)

// ManifestTableSize is the length in bytes of a manifest key table loaded from the local client profile.
const ManifestTableSize = 512

var manifestTableState struct {
	mu    sync.RWMutex
	table []byte
}

// SetManifestTable installs (or clears when nil) the 512-byte manifest table extracted locally from the user's
// own client installation.
func SetManifestTable(table []byte) error {
	if table == nil {
		manifestTableState.mu.Lock()
		manifestTableState.table = nil
		manifestTableState.mu.Unlock()
		return nil
	}
	if len(table) != ManifestTableSize {
		return failf("manifest table has %d bytes, want %d", len(table), ManifestTableSize)
	}
	cp := append([]byte(nil), table...)
	manifestTableState.mu.Lock()
	manifestTableState.table = cp
	manifestTableState.mu.Unlock()
	return nil
}

// HasManifestTable reports whether a local manifest table is currently loaded.
func HasManifestTable() bool {
	manifestTableState.mu.RLock()
	ok := len(manifestTableState.table) == ManifestTableSize
	manifestTableState.mu.RUnlock()
	return ok
}

func currentManifestTable() ([]byte, error) {
	manifestTableState.mu.RLock()
	t := manifestTableState.table
	manifestTableState.mu.RUnlock()
	if len(t) != ManifestTableSize {
		return nil, failf("client manifest table is not loaded: run 'openwatch client prepare --game <path>' first")
	}
	return t, nil
}

// cryptoHeader holds the manifest build field used to derive per-file AES-256-CBC parameters.
type cryptoHeader struct {
	build uint32
	count int32
}

// signedMod is the remainder of a by b, both cut to 32-bit signed integers, made non-negative.
func signedMod(a, b int64) int {
	x, y := int32(a), int32(b)
	r := x % y
	if r < 0 {
		r += y
	}
	return int(r)
}

// manifestKeys derives the AES-256-CBC key and IV for a local manifest ("cmf" or "trg") using the loaded
// local manifest table.
func manifestKeys(kind string, _ uint32, h cryptoHeader, name string) (key, iv []byte, err error) {
	if kind != "cmf" && kind != "trg" {
		return nil, nil, failf("no manifest kind %q", kind)
	}
	table, err := currentManifestTable()
	if err != nil {
		return nil, nil, err
	}
	key, iv = deriveManifestKeyIV(kind, h.build, sha1.Sum([]byte(name)), table)
	return key, iv, nil
}

func deriveManifestKeyIV(kind string, headerBuild uint32, digest [sha1.Size]byte, table []byte) (key, iv []byte) {
	key, iv = make([]byte, 32), make([]byte, 16)
	kidx := uint32(table[len(key)+256])
	for i := range key {
		key[i] = table[signedMod(int64(kidx), ManifestTableSize)]
		switch signedMod(int64(kidx), 3) {
		case 0:
			kidx += 103
		case 1:
			if headerBuild != 0 {
				kidx = uint32(signedMod(int64(int32(kidx*4)), int64(headerBuild)))
			}
		case 2:
			kidx--
		}
	}
	start := digest[5]
	if kind == "trg" {
		start = digest[7]
	}
	kidx = 2 * uint32(start)
	step := kidx % 61
	if kind == "cmf" && digest[6]&1 != 0 {
		step = 37
	}
	for i := range iv {
		iv[i] = table[signedMod(int64(kidx), ManifestTableSize)]
		kidx += step
		iv[i] ^= digest[signedMod(int64(kidx)-int64(i), sha1.Size)]
	}
	return key, iv
}

// decryptBlocks decrypts the whole 16-byte blocks of body with AES-256-CBC; a trailing partial block stays as-is.
func decryptBlocks(body, key, iv []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	out := append([]byte(nil), body...)
	whole := len(out) - len(out)%aes.BlockSize
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out[:whole], out[:whole])
	return out, nil
}

// VerifyCMFTable checks whether a candidate 512-byte table decrypts a local content manifest cleanly.
// Used strictly during local read-only profile preparation against the user's own installation.
func VerifyCMFTable(raw []byte, name string, table []byte) bool {
	if len(table) != ManifestTableSize || len(raw) < manifestHeader+aes.BlockSize {
		return false
	}
	if binary.LittleEndian.Uint32(raw[44:])>>8 != encryptedCMF {
		return false
	}
	headerBuild := binary.LittleEndian.Uint32(raw[0:4])
	if headerBuild == 0 {
		return false
	}
	entries := int(int32(binary.LittleEndian.Uint32(raw[40:])))
	dataCount := int(int32(binary.LittleEndian.Uint32(raw[32:])))
	bodyLen := len(raw) - manifestHeader
	if entries < 0 || dataCount < 0 || entries > bodyLen/manifestEntry || dataCount > (bodyLen-entries*manifestEntry)/manifestRecord {
		return false
	}
	key, iv := deriveManifestKeyIV("cmf", headerBuild, sha1.Sum([]byte(name)), table)
	block, err := aes.NewCipher(key)
	if err != nil {
		return false
	}
	// Fast reject on the first 16-byte block: first entry index must equal 1 when entries > 0.
	if entries > 0 {
		var first [aes.BlockSize]byte
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(first[:], raw[manifestHeader:manifestHeader+aes.BlockSize])
		if binary.LittleEndian.Uint32(first[:4]) != 1 {
			return false
		}
	}
	body, err := decryptBlocks(raw[manifestHeader:], key, iv)
	if err != nil {
		return false
	}
	entryBytes := entries * manifestEntry
	var prev uint64
	for k := range dataCount {
		at := entryBytes + k*manifestRecord
		guid := binary.LittleEndian.Uint64(body[at:])
		if k > 0 && prev >= guid {
			return false
		}
		prev = guid
	}
	return true
}
