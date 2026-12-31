// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"debug/pe"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"openwatch/internal/jamcodec"
)

const (
	defaultOwnDLLName = "openwatch.dll"

	// Known module roles recorded in ModuleStamp.Role.
	RoleOwnDLL  = "own-dll"
	RoleGameExe = "game-exe"
	RoleGameDLL = "game-dll"
)

// ModuleSection describes one PE section header captured in a ModuleStamp.
type ModuleSection struct {
	Name            string
	VirtualSize     uint32
	Characteristics uint32
}

// ModuleStamp holds the full SHA-256 digest, PE metadata, and optional OwCommit identifier of a known release or game
// binary used to label incoming 38201 module reports and verify launcher-reported DLL digests.
type ModuleStamp struct {
	Name          string // lowercase base file name
	Path          string // path on disk the stamp was read from
	Role          string // "own-dll", "game-exe", or "game-dll"
	Commit        string // OwCommit export value when readable
	SHA256        string // full 64-char lowercase hex SHA-256 of the file
	Machine       uint16
	MajorLinker   uint8
	MinorLinker   uint8
	SectionsCount uint8
	TimeDateStamp uint32
	SizeOfImage   uint32
	CheckSum      uint32
	EntryBytes    string // lowercase hex of up to 32 bytes at AddressOfEntryPoint
	// EntryHash is FNV-1a 64 over EntryBytes (informational; client reports use a separate hash, so matching ignores it).
	EntryHash uint64
	// Sections holds up to the first 32 PE section headers in wire order.
	Sections []ModuleSection
}

// ShortSHA256 returns the first 12 hex characters of SHA256 for compact log messages.
func (m ModuleStamp) ShortSHA256() string {
	if len(m.SHA256) <= 12 {
		return m.SHA256
	}
	return m.SHA256[:12]
}

// Summary formats a concise human-readable description of the module stamp for server logs.
func (m ModuleStamp) Summary() string {
	commit := m.Commit
	if commit == "" {
		commit = "unknown-commit"
	}
	role := m.Role
	if role == "" {
		role = RoleOwnDLL
	}
	return fmt.Sprintf("%s [%s] (commit %s, ts 0x%08X, img 0x%X, sha256 %s)",
		m.Name, role, commit, m.TimeDateStamp, m.SizeOfImage, m.ShortSHA256())
}

// ReadModuleStamp parses the PE headers, entry bytes, full SHA-256 digest, and optional OwCommit export from path.
func ReadModuleStamp(path, role string) (ModuleStamp, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ModuleStamp{}, err
	}
	f, err := pe.NewFile(bytes.NewReader(raw))
	if err != nil {
		return ModuleStamp{}, fmt.Errorf("parse PE %s: %w", path, err)
	}
	defer f.Close()

	if role == "" {
		role = RoleOwnDLL
	}
	sum := sha256.Sum256(raw)
	stamp := ModuleStamp{
		Name:          strings.ToLower(filepath.Base(path)),
		Path:          path,
		Role:          role,
		SHA256:        hex.EncodeToString(sum[:]),
		Machine:       f.Machine,
		SectionsCount: uint8(min(len(f.Sections), 255)),
		TimeDateStamp: f.TimeDateStamp,
	}

	for _, sec := range f.Sections[:min(len(f.Sections), 32)] {
		stamp.Sections = append(stamp.Sections, ModuleSection{
			Name:            sec.Name,
			VirtualSize:     sec.VirtualSize,
			Characteristics: sec.Characteristics,
		})
	}

	var entryAddr uint32
	var exportAddr, exportSize uint32
	switch oh := f.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		stamp.MajorLinker = oh.MajorLinkerVersion
		stamp.MinorLinker = oh.MinorLinkerVersion
		stamp.SizeOfImage = oh.SizeOfImage
		stamp.CheckSum = oh.CheckSum
		entryAddr = oh.AddressOfEntryPoint
		if len(oh.DataDirectory) > pe.IMAGE_DIRECTORY_ENTRY_EXPORT {
			exportAddr = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_EXPORT].VirtualAddress
			exportSize = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_EXPORT].Size
		}
	case *pe.OptionalHeader32:
		stamp.MajorLinker = oh.MajorLinkerVersion
		stamp.MinorLinker = oh.MinorLinkerVersion
		stamp.SizeOfImage = oh.SizeOfImage
		stamp.CheckSum = oh.CheckSum
		entryAddr = oh.AddressOfEntryPoint
		if len(oh.DataDirectory) > pe.IMAGE_DIRECTORY_ENTRY_EXPORT {
			exportAddr = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_EXPORT].VirtualAddress
			exportSize = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_EXPORT].Size
		}
	default:
		return ModuleStamp{}, errors.New("unsupported PE optional header")
	}

	if eb := readImageBytes(raw, f, entryAddr, 32); len(eb) > 0 {
		stamp.EntryBytes = hex.EncodeToString(eb)
		h := fnv.New64a()
		_, _ = h.Write(eb)
		stamp.EntryHash = h.Sum64()
	}
	if exportAddr != 0 && exportSize >= 40 {
		stamp.Commit = readOwCommitExport(raw, f, exportAddr)
	}
	return stamp, nil
}

// DefaultKnownModules stamps readable PE files from dllPaths, <server executable dir>/openwatch.dll, and optionally
// the operator-configured gameExePath, skipping missing files and deduplicating identical stamps.
func DefaultKnownModules(dllPaths []string, gameExePath string) []ModuleStamp {
	type candidate struct {
		path string
		role string
	}
	var candidates []candidate
	for _, p := range dllPaths {
		if p != "" {
			candidates = append(candidates, candidate{path: p, role: RoleOwnDLL})
		}
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		candidates = append(candidates, candidate{
			path: filepath.Join(filepath.Dir(exe), defaultOwnDLLName),
			role: RoleOwnDLL,
		})
	}
	if gameExePath != "" {
		candidates = append(candidates, candidate{path: gameExePath, role: RoleGameExe})
	}

	var out []ModuleStamp
	seen := map[string]bool{}
	for _, c := range candidates {
		abs, err := filepath.Abs(c.path)
		if err != nil {
			abs = c.path
		}
		stamp, err := ReadModuleStamp(abs, c.role)
		if err != nil {
			continue
		}
		key := fmt.Sprintf("%s:%s:%08x:%08x:%s", stamp.Role, stamp.SHA256, stamp.TimeDateStamp, stamp.SizeOfImage, stamp.EntryBytes)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, stamp)
	}
	return out
}

// VerifyOwnDLLHash reports whether sha256Hex matches the full SHA-256 of any known own-dll stamp.
func VerifyOwnDLLHash(known []ModuleStamp, sha256Hex string) bool {
	got := strings.ToLower(strings.TrimSpace(sha256Hex))
	if len(got) != 64 {
		return false
	}
	if _, err := hex.DecodeString(got); err != nil {
		return false
	}
	gotBytes := []byte(got)
	for _, stamp := range known {
		if stamp.Role != RoleOwnDLL || len(stamp.SHA256) != 64 {
			continue
		}
		if subtle.ConstantTimeCompare(gotBytes, []byte(strings.ToLower(stamp.SHA256))) == 1 {
			return true
		}
	}
	return false
}

func readImageBytes(raw []byte, f *pe.File, vaddr uint32, n int) []byte {
	off, ok := imageFileOffset(f, vaddr)
	if !ok || int(off) >= len(raw) {
		return nil
	}
	end := min(int(off)+n, len(raw))
	return raw[off:end]
}

func imageFileOffset(f *pe.File, vaddr uint32) (uint32, bool) {
	if vaddr == 0 {
		return 0, false
	}
	for _, s := range f.Sections {
		span := max(s.VirtualSize, s.Size)
		if vaddr >= s.VirtualAddress && vaddr < s.VirtualAddress+span {
			return s.Offset + (vaddr - s.VirtualAddress), true
		}
	}
	return 0, false
}

// readOwCommitExport reads the C string returned by a standard x64 `lea rax, [rip+disp32]; ret` OwCommit export.
func readOwCommitExport(raw []byte, f *pe.File, exportAddr uint32) string {
	dir := readImageBytes(raw, f, exportAddr, 40)
	if len(dir) < 40 {
		return ""
	}
	numNames := binary.LittleEndian.Uint32(dir[24:28])
	addrFuncs := binary.LittleEndian.Uint32(dir[28:32])
	addrNames := binary.LittleEndian.Uint32(dir[32:36])
	addrOrds := binary.LittleEndian.Uint32(dir[36:40])
	if numNames == 0 || numNames > 1024 {
		return ""
	}
	for i := uint32(0); i < numNames; i++ {
		namePtr := readImageBytes(raw, f, addrNames+i*4, 4)
		if len(namePtr) < 4 {
			return ""
		}
		nameAddr := binary.LittleEndian.Uint32(namePtr)
		if readCString(raw, f, nameAddr, 32) != "OwCommit" {
			continue
		}
		ordBytes := readImageBytes(raw, f, addrOrds+i*2, 2)
		if len(ordBytes) < 2 {
			return ""
		}
		ord := binary.LittleEndian.Uint16(ordBytes)
		fnPtr := readImageBytes(raw, f, addrFuncs+uint32(ord)*4, 4)
		if len(fnPtr) < 4 {
			return ""
		}
		fnAddr := binary.LittleEndian.Uint32(fnPtr)
		code := readImageBytes(raw, f, fnAddr, 8)
		if len(code) < 8 || code[0] != 0x48 || code[1] != 0x8D || code[2] != 0x05 || code[7] != 0xC3 {
			return ""
		}
		rel := int32(binary.LittleEndian.Uint32(code[3:7]))
		strAddr := uint32(int64(fnAddr) + 7 + int64(rel))
		return readCString(raw, f, strAddr, 64)
	}
	return ""
}

func readCString(raw []byte, f *pe.File, vaddr uint32, maxLen int) string {
	b := readImageBytes(raw, f, vaddr, maxLen)
	if idx := slices.Index(b, 0); idx >= 0 {
		b = b[:idx]
	}
	return string(b)
}

func winBaseName(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		p = p[i+1:]
	}
	return strings.TrimSpace(p)
}

// peMismatch compares every PE field carried by a Type (1,3) module report against stamp and returns the first mismatch
// ("" when all fields match). Missing fields always fail the comparison.
func peMismatch(stamp ModuleStamp, mod jamcodec.Message) string {
	fields := []struct {
		name string
		want uint64
	}{
		{"machine", uint64(stamp.Machine)},
		{"timeDateStamp", uint64(stamp.TimeDateStamp)},
		{"sizeOfImage", uint64(stamp.SizeOfImage)},
		{"checkSum", uint64(stamp.CheckSum)},
		{"majorLinker", uint64(stamp.MajorLinker)},
		{"minorLinker", uint64(stamp.MinorLinker)},
		{"sectionsCount", uint64(stamp.SectionsCount)},
	}
	for _, f := range fields {
		if got, ok := jamcodec.Uint(mod[f.name]); !ok || got != f.want {
			return f.name
		}
	}
	if eb, _ := mod["entryBytes"].(string); stamp.EntryBytes == "" || !strings.EqualFold(eb, stamp.EntryBytes) {
		return "entryBytes"
	}
	if !sectionsMatch(stamp.Sections, mod["sections"]) {
		return "sections"
	}
	return ""
}

func sectionsMatch(want []ModuleSection, reported any) bool {
	var got []jamcodec.Message
	switch x := reported.(type) {
	case []jamcodec.Message:
		got = x
	case []any:
		for _, item := range x {
			m, ok := item.(jamcodec.Message)
			if !ok {
				return false
			}
			got = append(got, m)
		}
	default:
		return false
	}
	if len(want) == 0 || len(got) != len(want) {
		return false
	}
	for i, w := range want {
		name, _ := got[i]["name"].(string)
		vs, okVS := jamcodec.Uint(got[i]["virtualSize"])
		ch, okCh := jamcodec.Uint(got[i]["characteristics"])
		if name != w.Name || !okVS || !okCh || uint32(vs) != w.VirtualSize || uint32(ch) != w.Characteristics {
			return false
		}
	}
	return true
}

// tagReleaseModule labels a decoded Type (1,3) module report using known stamps. An exact PE match gets "release";
// a report claiming a known module's file name (or openwatch.dll / openwatch.pdb) without matching gets "impersonation".
func tagReleaseModule(known []ModuleStamp, mod jamcodec.Message) (release jamcodec.Message, impersonation bool) {
	if mod == nil || len(known) == 0 {
		return nil, false
	}
	for _, stamp := range known {
		if peMismatch(stamp, mod) == "" {
			release = jamcodec.Message{"build": stamp.SHA256}
			if stamp.Role != "" {
				release["role"] = stamp.Role
			}
			if stamp.Commit != "" {
				release["commit"] = stamp.Commit
			}
			mod["release"] = release
			return release, false
		}
	}
	dllBase, _ := mod["dllFile"].(string)
	if dllBase == "" {
		p, _ := mod["dllPath"].(string)
		dllBase = strings.ToLower(winBaseName(p))
	}
	pdbBase, _ := mod["pdbFile"].(string)
	if pdbBase == "" {
		p, _ := mod["pdbPath"].(string)
		pdbBase = strings.ToLower(winBaseName(p))
	}
	claimed := dllBase == defaultOwnDLLName || pdbBase == "openwatch.pdb"
	ref := known[0]
	for _, stamp := range known {
		if dllBase != "" && dllBase == stamp.Name {
			claimed = true
			ref = stamp
			break
		}
	}
	if !claimed {
		return nil, false
	}
	mod["impersonation"] = true
	mod["mismatch"] = peMismatch(ref, mod)
	return nil, true
}
