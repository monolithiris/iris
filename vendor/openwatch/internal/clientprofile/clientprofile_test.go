// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package clientprofile

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/casc"
	"openwatch/internal/jamhandshake"
	"openwatch/internal/launcher"
)

// buildSyntheticPE constructs a minimal valid 64-bit PE image in memory containing synthetic .text, .rdata, and
// .data sections so profile extraction can be tested completely offline with zero proprietary files.
func buildSyntheticPE(t *testing.T) (exeBytes, cmfRaw, wantBlobKey, wantManifestTable []byte) {
	t.Helper()

	const (
		imageBase = uint64(0x100000000)
		textVA    = uint32(0x1000)
		textSize  = uint32(0x2000)
		rdataVA   = uint32(0x4000)
		rdataSize = uint32(0x4000)
		dataVA    = uint32(0x8000)
		dataSize  = uint32(0x2000)
		hdrSize   = uint32(0x400)
	)

	text := make([]byte, textSize)
	rdata := make([]byte, rdataSize)
	dataSec := make([]byte, dataSize)

	// Place synthetic 15-slot SSL vtable near "ssl_filter_not_destroyed".
	for i := range 15 {
		binary.LittleEndian.PutUint64(rdata[0x200+i*8:], imageBase+uint64(textVA)+uint64(0x100+i*0x20))
	}
	copy(rdata[0x300:], "ssl_filter_not_destroyed\x00")

	// Place synthetic 10-slot byte-stream vtable near "cannot_find_SSLFilter".
	for i := range 10 {
		binary.LittleEndian.PutUint64(rdata[0x1200+i*8:], imageBase+uint64(textVA)+uint64(0x500+i*0x20))
	}
	copy(rdata[0x1300:], "cannot_find_SSLFilter\x00")

	// Place synthetic 64-byte state-blob key right after the generic HTTP method anchor.
	anchor := "Unhandled Telemetry HTTP method %d\x00"
	copy(rdata[0x2000:], anchor)
	wantBlobKey = make([]byte, jamhandshake.StateBlobKeySize)
	for i := range wantBlobKey {
		wantBlobKey[i] = byte((i*73 + 19) & 0xFF)
		if wantBlobKey[i] == 0 {
			wantBlobKey[i] = 1
		}
	}
	copy(rdata[0x2040:], wantBlobKey)

	// Place synthetic 512-byte manifest table in .data.
	wantManifestTable = make([]byte, casc.ManifestTableSize)
	for i := range wantManifestTable {
		// Deterministic non-zero high-entropy permutation pattern.
		v := byte((i*131 + (i/16)*17 + 7) & 0xFF)
		if v == 0 {
			v = 0xFE
		}
		wantManifestTable[i] = v
	}
	copy(dataSec[0x400:], wantManifestTable)

	// Build a matching synthetic encrypted CMF verified by casc.VerifyCMFTable.
	const (
		cmfName = "synthetic.cmf"
		buildNo = 55555
	)
	body := make([]byte, 20+2*29)
	binary.LittleEndian.PutUint32(body[0:4], 1)
	binary.LittleEndian.PutUint64(body[20:], 0x0400000000000001)
	binary.LittleEndian.PutUint64(body[20+29:], 0x0400000000000002)
	pad := aes.BlockSize - len(body)%aes.BlockSize
	body = append(body, bytes.Repeat([]byte{byte(pad)}, pad)...)

	// Derive key/IV matching casc's AES-256-CBC schedule using the synthetic table.
	key, iv := syntheticManifestKeyIV(buildNo, sha1.Sum([]byte(cmfName)), wantManifestTable)
	blk, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("aes: %v", err)
	}
	enc := make([]byte, len(body))
	cipher.NewCBCEncrypter(blk, iv).CryptBlocks(enc, body)
	cmfRaw = make([]byte, 48+len(enc))
	binary.LittleEndian.PutUint32(cmfRaw[0:4], buildNo)
	binary.LittleEndian.PutUint32(cmfRaw[32:36], 2)
	binary.LittleEndian.PutUint32(cmfRaw[40:44], 1)
	binary.LittleEndian.PutUint32(cmfRaw[44:48], 0x636D66<<8|1)
	copy(cmfRaw[48:], enc)

	// Assemble minimal PE64 header + 3 sections.
	hdr := make([]byte, hdrSize)
	copy(hdr[0:2], "MZ")
	binary.LittleEndian.PutUint32(hdr[0x3C:0x40], 0x80)
	peOff := 0x80
	copy(hdr[peOff:peOff+4], "PE\x00\x00")
	// COFF FileHeader (20 bytes)
	fh := peOff + 4
	binary.LittleEndian.PutUint16(hdr[fh+0:], 0x8664)     // Machine AMD64
	binary.LittleEndian.PutUint16(hdr[fh+2:], 3)          // NumberOfSections
	binary.LittleEndian.PutUint32(hdr[fh+4:], 0x65000001) // TimeDateStamp
	binary.LittleEndian.PutUint16(hdr[fh+16:], 0xF0)      // SizeOfOptionalHeader (PE32+ = 240)
	binary.LittleEndian.PutUint16(hdr[fh+18:], 0x0022)    // Characteristics
	// OptionalHeader64 (240 bytes)
	oh := fh + 20
	binary.LittleEndian.PutUint16(hdr[oh+0:], 0x20B)      // PE32+ magic
	binary.LittleEndian.PutUint64(hdr[oh+24:], imageBase) // ImageBase
	binary.LittleEndian.PutUint32(hdr[oh+32:], 0x1000)    // SectionAlignment
	binary.LittleEndian.PutUint32(hdr[oh+36:], 0x200)     // FileAlignment
	binary.LittleEndian.PutUint32(hdr[oh+56:], 0xA000)    // SizeOfImage
	binary.LittleEndian.PutUint32(hdr[oh+60:], hdrSize)   // SizeOfHeaders
	binary.LittleEndian.PutUint32(hdr[oh+64:], 0x123456)  // CheckSum
	binary.LittleEndian.PutUint32(hdr[oh+108:], 16)       // NumberOfRvaAndSizes

	// Section headers (3 * 40 bytes)
	sh := oh + 0xF0
	writeSect := func(idx int, name string, va, vsz, roff, rsz uint32) {
		o := sh + idx*40
		copy(hdr[o:o+8], name)
		binary.LittleEndian.PutUint32(hdr[o+8:], vsz)
		binary.LittleEndian.PutUint32(hdr[o+12:], va)
		binary.LittleEndian.PutUint32(hdr[o+16:], rsz)
		binary.LittleEndian.PutUint32(hdr[o+20:], roff)
	}
	textOff := hdrSize
	rdataOff := textOff + textSize
	dataOff := rdataOff + rdataSize
	writeSect(0, ".text", textVA, textSize, textOff, textSize)
	writeSect(1, ".rdata", rdataVA, rdataSize, rdataOff, rdataSize)
	writeSect(2, ".data", dataVA, dataSize, dataOff, dataSize)

	exeBytes = append(append(append(hdr, text...), rdata...), dataSec...)
	return exeBytes, cmfRaw, wantBlobKey, wantManifestTable
}

func syntheticManifestKeyIV(headerBuild uint32, digest [sha1.Size]byte, table []byte) (key, iv []byte) {
	smod := func(a, b int64) int {
		r := int32(a) % int32(b)
		if r < 0 {
			r += int32(b)
		}
		return int(r)
	}
	key, iv = make([]byte, 32), make([]byte, 16)
	kidx := uint32(table[len(key)+256])
	for i := range key {
		key[i] = table[smod(int64(kidx), 512)]
		switch smod(int64(kidx), 3) {
		case 0:
			kidx += 103
		case 1:
			kidx = uint32(smod(int64(int32(kidx*4)), int64(headerBuild)))
		case 2:
			kidx--
		}
	}
	kidx = 2 * uint32(digest[5])
	step := kidx % 61
	if digest[6]&1 != 0 {
		step = 37
	}
	for i := range iv {
		iv[i] = table[smod(int64(kidx), 512)]
		kidx += step
		iv[i] ^= digest[smod(int64(kidx)-int64(i), sha1.Size)]
	}
	return key, iv
}

func TestPrepareSaveLoadAndApplySyntheticPE(t *testing.T) {
	t.Cleanup(func() {
		_ = casc.SetManifestTable(nil)
		_ = jamhandshake.SetDefaultStateBlobKey(nil)
		launcher.SetDefaultIdentity(launcher.Identity{})
		launcher.SetDefaultRelayBuild(launcher.RelayBuildSpec{})
		launcher.SetDefaultWardenBuild(launcher.WardenBuildSpec{})
	})

	exeBytes, cmfRaw, wantBlobKey, wantTable := buildSyntheticPE(t)
	p, err := prepareFromBytes("synthetic.exe", exeBytes, cmfRaw, "synthetic.cmf")
	if err != nil {
		t.Fatalf("prepareFromBytes: %v", err)
	}
	if p.Relay.SSLTable != 0x4200 || p.Relay.StreamTable != 0x5200 {
		t.Fatalf("unexpected vtables: ssl=%#x stream=%#x", p.Relay.SSLTable, p.Relay.StreamTable)
	}
	gotBlob, err := p.StateBlobKeyBytes()
	if err != nil || !bytes.Equal(gotBlob, wantBlobKey) {
		t.Fatalf("state blob key mismatch: err=%v", err)
	}
	gotTable, err := p.ManifestTableBytes()
	if err != nil || !bytes.Equal(gotTable, wantTable) {
		t.Fatalf("manifest table mismatch: err=%v", err)
	}

	path := filepath.Join(t.TempDir(), FileName)
	if err := Save(path, p); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded != p {
		t.Fatalf("loaded profile differs from saved profile")
	}
	if err := Apply(loaded); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if !casc.HasManifestTable() {
		t.Fatalf("expected casc manifest table applied")
	}
	if got := jamhandshake.DefaultStateBlobKey(); !bytes.Equal(got, wantBlobKey) {
		t.Fatalf("expected jamhandshake state blob key applied")
	}
	if got := launcher.DefaultIdentity(); got.Size != int64(len(exeBytes)) || got.SHA256 != p.Identity.SHA256 {
		t.Fatalf("unexpected launcher default identity: %+v", got)
	}
	if got := launcher.DefaultRelayBuild(); !got.Valid() || got.SSLTable != 0x4200 || got.StreamTable != 0x5200 {
		t.Fatalf("unexpected launcher default relay build: %+v", got)
	}
	if !launcher.DefaultWardenBuild().IsZero() {
		t.Fatalf("expected empty default warden build when profile omits warden")
	}

	// Optional local warden block round-trips through JSON and applies to launcher defaults.
	p.Warden = &WardenBuild{
		SystemTable:    0x1000,
		ListenerTable:  0x1100,
		ListenerSlots:  [5]uint32{0x3300, 0x3310, 0x3320, 0x3330, 0x3340},
		HandlerTable:   0x1200,
		HandlerSlots:   [4]uint32{0x3400, 0x3410, 0x3420, 0x3430},
		Receive:        0x3000,
		MessageID:      0x3100,
		WardenBlob:     0x3200,
		ReceiveCode:    hex.EncodeToString(bytes.Repeat([]byte{0x90}, launcher.WardenReceiveCodeLen)),
		MessageIDCode:  hex.EncodeToString(bytes.Repeat([]byte{0x90}, launcher.WardenMsgIDCodeLen)),
		WardenBlobCode: hex.EncodeToString(bytes.Repeat([]byte{0x90}, launcher.WardenBlobCodeLen)),
		Systems:        0x2000,
		SystemsKey:     0x2013,
		SystemsMask:    0x1122334455667788,
		Group:          0x500,
		Blocked:        20820,
	}
	wPath := filepath.Join(t.TempDir(), FileName)
	if err := Save(wPath, p); err != nil {
		t.Fatalf("Save with warden: %v", err)
	}
	wLoaded, err := Load(wPath)
	if err != nil || wLoaded.Warden == nil {
		t.Fatalf("Load with warden: %+v, %v", wLoaded.Warden, err)
	}
	if err := Apply(wLoaded); err != nil {
		t.Fatalf("Apply with warden: %v", err)
	}
	if got := launcher.DefaultWardenBuild(); !got.Valid() || got.Blocked != 20820 || got.SystemTable != 0x1000 {
		t.Fatalf("unexpected launcher default warden build: %+v", got)
	}
}

func TestPrepareAgainstLocalInstallIfProvided(t *testing.T) {
	exe := os.Getenv("OW_CLIENT_EXE")
	if exe == "" {
		t.Skip("OW_CLIENT_EXE not set")
	}
	t.Cleanup(func() {
		_ = casc.SetManifestTable(nil)
		_ = jamhandshake.SetDefaultStateBlobKey(nil)
		launcher.SetDefaultIdentity(launcher.Identity{})
		launcher.SetDefaultRelayBuild(launcher.RelayBuildSpec{})
		launcher.SetDefaultWardenBuild(launcher.WardenBuildSpec{})
	})
	p, err := Prepare(exe)
	if err != nil {
		t.Fatalf("Prepare(%s): %v", exe, err)
	}
	if err := p.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if err := Apply(p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	root, err := casc.GameRoot(exe)
	if err != nil {
		t.Fatalf("GameRoot: %v", err)
	}
	in, err := casc.OpenInstall(root)
	if err != nil {
		t.Fatalf("OpenInstall: %v", err)
	}
	m, err := in.Manifest(casc.RootManifest)
	if err != nil {
		t.Fatalf("Manifest(RootManifest): %v", err)
	}
	if len(m.All()) == 0 {
		t.Fatalf("expected non-empty RootManifest after Apply")
	}
}
