// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package clientprofile extracts and caches local client compatibility parameters strictly read-only from the
// user's own installed game executable and local CASC storage. OpenWatch commits zero proprietary keys, lookup
// tables, binary RVAs, or executable hashes to the repository; everything is derived locally on the user's machine
// and stored in a gitignored local profile file.
package clientprofile

import (
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"openwatch/internal/casc"
	"openwatch/internal/fileutil"
	"openwatch/internal/jamhandshake"
	"openwatch/internal/launcher"
)

const (
	// FormatVersion is the current on-disk JSON schema version.
	FormatVersion = 1
	// FileName is the default local profile file name inside local/ or user cache.
	FileName = "client_profile.json"
	// EnvProfilePath overrides the local profile path when set (useful for headless/container servers).
	EnvProfilePath = "OPENWATCH_CLIENT_PROFILE"
)

// Identity records the user's local client executable size and SHA-256.
type Identity struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// RelayBuild records local PE headers and runtime transport vtable RVAs derived from the user's executable.
type RelayBuild struct {
	TimeDateStamp uint32     `json:"time_date_stamp"`
	SizeOfImage   uint32     `json:"size_of_image"`
	CheckSum      uint32     `json:"check_sum"`
	StreamTable   uint32     `json:"stream_table"`
	StreamSlots   [10]uint32 `json:"stream_slots"`
	SSLTable      uint32     `json:"ssl_table"`
	SSLSlots      [15]uint32 `json:"ssl_slots"`
	SSLPtr        uint32     `json:"ssl_ptr"`
	Host          uint32     `json:"host"`
	Port          uint32     `json:"port"`
	Flag          uint32     `json:"flag"`
	SockSet       uint32     `json:"sockset"`
	Sock          uint32     `json:"sock"`
	StateVFunc    uint32     `json:"state_vfunc"`
}

// WardenBuild records optional local Warden guard parameters derived on the user's machine.
type WardenBuild struct {
	SystemTable    uint32    `json:"system_table"`
	ListenerTable  uint32    `json:"listener_table"`
	ListenerSlots  [5]uint32 `json:"listener_slots"`
	HandlerTable   uint32    `json:"handler_table"`
	HandlerSlots   [4]uint32 `json:"handler_slots"`
	Receive        uint32    `json:"receive"`
	MessageID      uint32    `json:"message_id"`
	WardenBlob     uint32    `json:"warden_blob"`
	ReceiveCode    string    `json:"receive_code"`
	MessageIDCode  string    `json:"message_id_code"`
	WardenBlobCode string    `json:"warden_blob_code"`
	Systems        uint32    `json:"systems"`
	SystemsKey     uint32    `json:"systems_key"`
	SystemsMask    uint64    `json:"systems_mask"`
	Group          uint32    `json:"group"`
	Blocked        uint32    `json:"blocked"`
}

// ToSpec validates and converts w into a launcher.WardenBuildSpec.
func (w WardenBuild) ToSpec() (launcher.WardenBuildSpec, error) {
	rec, err := hex.DecodeString(strings.TrimSpace(w.ReceiveCode))
	if err != nil || len(rec) != launcher.WardenReceiveCodeLen {
		return launcher.WardenBuildSpec{}, fmt.Errorf("clientprofile: invalid warden.receive_code (want %d hex bytes)", launcher.WardenReceiveCodeLen)
	}
	mid, err := hex.DecodeString(strings.TrimSpace(w.MessageIDCode))
	if err != nil || len(mid) != launcher.WardenMsgIDCodeLen {
		return launcher.WardenBuildSpec{}, fmt.Errorf("clientprofile: invalid warden.message_id_code (want %d hex bytes)", launcher.WardenMsgIDCodeLen)
	}
	blob, err := hex.DecodeString(strings.TrimSpace(w.WardenBlobCode))
	if err != nil || len(blob) != launcher.WardenBlobCodeLen {
		return launcher.WardenBuildSpec{}, fmt.Errorf("clientprofile: invalid warden.warden_blob_code (want %d hex bytes)", launcher.WardenBlobCodeLen)
	}
	spec := launcher.WardenBuildSpec{
		SystemTable:   w.SystemTable,
		ListenerTable: w.ListenerTable,
		ListenerSlots: w.ListenerSlots,
		HandlerTable:  w.HandlerTable,
		HandlerSlots:  w.HandlerSlots,
		Receive:       w.Receive,
		MessageID:     w.MessageID,
		WardenBlob:    w.WardenBlob,
		Systems:       w.Systems,
		SystemsKey:    w.SystemsKey,
		SystemsMask:   w.SystemsMask,
		Group:         w.Group,
		Blocked:       w.Blocked,
	}
	copy(spec.ReceiveCode[:], rec)
	copy(spec.MessageIDCode[:], mid)
	copy(spec.WardenBlobCode[:], blob)
	if !spec.Valid() {
		return launcher.WardenBuildSpec{}, errors.New("clientprofile: incomplete warden layout")
	}
	return spec, nil
}

// Profile is the locally extracted, gitignored client metadata file.
type Profile struct {
	Version       int          `json:"version"`
	GamePath      string       `json:"game_path,omitempty"`
	Identity      Identity     `json:"identity"`
	Relay         RelayBuild   `json:"relay"`
	Warden        *WardenBuild `json:"warden,omitempty"`
	StateBlobKey  string       `json:"state_blob_key"`
	ManifestTable string       `json:"manifest_table"`
}

// DefaultPath returns <localDir>/client_profile.json.
func DefaultPath(localDir string) string {
	return filepath.Join(localDir, FileName)
}

// UserCachePath returns <UserCacheDir>/OpenWatch/client_profile.json.
func UserCachePath() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "OpenWatch", FileName), nil
}

// StateBlobKeyBytes decodes and validates the 64-byte state-blob HMAC key.
func (p Profile) StateBlobKeyBytes() ([]byte, error) {
	b, err := hex.DecodeString(strings.TrimSpace(p.StateBlobKey))
	if err != nil || len(b) != jamhandshake.StateBlobKeySize {
		return nil, fmt.Errorf("clientprofile: invalid state_blob_key (want %d hex bytes)", jamhandshake.StateBlobKeySize)
	}
	return b, nil
}

// ManifestTableBytes decodes and validates the 512-byte manifest table.
func (p Profile) ManifestTableBytes() ([]byte, error) {
	b, err := hex.DecodeString(strings.TrimSpace(p.ManifestTable))
	if err != nil || len(b) != casc.ManifestTableSize {
		return nil, fmt.Errorf("clientprofile: invalid manifest_table (want %d hex bytes)", casc.ManifestTableSize)
	}
	return b, nil
}

// Validate checks that every required field of p is well-formed.
func (p Profile) Validate() error {
	if p.Version != FormatVersion {
		return fmt.Errorf("clientprofile: unsupported version %d (want %d)", p.Version, FormatVersion)
	}
	if p.Identity.Size <= 0 {
		return errors.New("clientprofile: missing executable size")
	}
	sum, err := hex.DecodeString(p.Identity.SHA256)
	if err != nil || len(sum) != sha256.Size {
		return errors.New("clientprofile: invalid executable sha256")
	}
	if p.Relay.TimeDateStamp == 0 || p.Relay.SizeOfImage == 0 || p.Relay.StreamTable == 0 || p.Relay.SSLTable == 0 {
		return errors.New("clientprofile: incomplete relay layout")
	}
	if _, err := p.StateBlobKeyBytes(); err != nil {
		return err
	}
	if _, err := p.ManifestTableBytes(); err != nil {
		return err
	}
	if p.Warden != nil {
		if _, err := p.Warden.ToSpec(); err != nil {
			return err
		}
	}
	return nil
}

// Save writes p atomically to path with owner-only permissions.
func Save(path string, p Profile) error {
	if err := p.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return fileutil.WriteAtomic(path, raw, 0o600)
}

// Load reads and validates a local client profile JSON file.
func Load(path string) (Profile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Profile{}, err
	}
	var p Profile
	if err := json.Unmarshal(raw, &p); err != nil {
		return Profile{}, fmt.Errorf("clientprofile: parse %s: %w", path, err)
	}
	if err := p.Validate(); err != nil {
		return Profile{}, fmt.Errorf("%s: %w", path, err)
	}
	return p, nil
}

// Apply installs p's parameters into casc, jamhandshake, and launcher for the current process.
func Apply(p Profile) error {
	if err := p.Validate(); err != nil {
		return err
	}
	table, err := p.ManifestTableBytes()
	if err != nil {
		return err
	}
	blobKey, err := p.StateBlobKeyBytes()
	if err != nil {
		return err
	}
	if err := casc.SetManifestTable(table); err != nil {
		return err
	}
	if err := jamhandshake.SetDefaultStateBlobKey(blobKey); err != nil {
		return err
	}
	launcher.SetDefaultIdentity(launcher.Identity{
		Size:   p.Identity.Size,
		SHA256: p.Identity.SHA256,
	})
	launcher.SetDefaultRelayBuild(launcher.RelayBuildSpec{
		TimeDateStamp: p.Relay.TimeDateStamp,
		SizeOfImage:   p.Relay.SizeOfImage,
		CheckSum:      p.Relay.CheckSum,
		StreamTable:   p.Relay.StreamTable,
		StreamSlots:   p.Relay.StreamSlots,
		SSLTable:      p.Relay.SSLTable,
		SSLSlots:      p.Relay.SSLSlots,
		SSLPtr:        p.Relay.SSLPtr,
		Host:          p.Relay.Host,
		Port:          p.Relay.Port,
		Flag:          p.Relay.Flag,
		SockSet:       p.Relay.SockSet,
		Sock:          p.Relay.Sock,
		StateVFunc:    p.Relay.StateVFunc,
	})
	if p.Warden != nil {
		spec, err := p.Warden.ToSpec()
		if err != nil {
			return err
		}
		launcher.SetDefaultWardenBuild(spec)
	} else {
		launcher.SetDefaultWardenBuild(launcher.WardenBuildSpec{})
	}
	return nil
}

// LoadOrPrepare loads an existing profile (checking EnvProfilePath, profilePath, and UserCachePath),
// or derives and saves a fresh profile from gamePath when none exists or when gamePath's file size changed.
func LoadOrPrepare(profilePath, gamePath string) (Profile, error) {
	candidates := []string{}
	if env := strings.TrimSpace(os.Getenv(EnvProfilePath)); env != "" {
		candidates = append(candidates, env)
	}
	if profilePath != "" {
		candidates = append(candidates, profilePath)
	}
	if userPath, err := UserCachePath(); err == nil && userPath != profilePath {
		candidates = append(candidates, userPath)
	}

	var gameInfo os.FileInfo
	if gamePath != "" {
		if fi, err := os.Stat(gamePath); err == nil && fi.Mode().IsRegular() {
			gameInfo = fi
		}
	}

	for _, cand := range candidates {
		p, err := Load(cand)
		if err != nil {
			continue
		}
		if gameInfo != nil && p.Identity.Size != gameInfo.Size() {
			continue
		}
		return p, nil
	}

	if gamePath == "" {
		return Profile{}, errors.New("client profile not found: run 'openwatch client prepare --game <path>' first")
	}
	p, err := Prepare(gamePath)
	if err != nil {
		return Profile{}, err
	}
	savePath := profilePath
	if savePath == "" {
		if userPath, err := UserCachePath(); err == nil {
			savePath = userPath
		}
	}
	if savePath != "" {
		if err := Save(savePath, p); err != nil {
			return Profile{}, err
		}
	}
	return p, nil
}

// Prepare inspects the user's local game executable and local CASC root manifest read-only to derive
// every build-specific compatibility parameter without modifying any game file.
func Prepare(gamePath string) (Profile, error) {
	abs, err := filepath.Abs(gamePath)
	if err != nil {
		return Profile{}, err
	}
	exeBytes, err := os.ReadFile(abs)
	if err != nil {
		return Profile{}, err
	}
	root, err := casc.GameRoot(abs)
	if err != nil {
		return Profile{}, fmt.Errorf("clientprofile: locate local CASC root: %w", err)
	}
	cmfRaw, err := casc.ReadRootManifestRaw(root)
	if err != nil {
		return Profile{}, fmt.Errorf("clientprofile: read local root manifest: %w", err)
	}
	p, err := prepareFromBytes(abs, exeBytes, cmfRaw, casc.RootManifest)
	if err != nil {
		return Profile{}, err
	}
	return p, nil
}

func prepareFromBytes(gamePath string, exeBytes, cmfRaw []byte, cmfName string) (Profile, error) {
	f, err := pe.NewFile(bytes.NewReader(exeBytes))
	if err != nil {
		return Profile{}, fmt.Errorf("clientprofile: parse PE: %w", err)
	}
	defer f.Close()

	opt, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok {
		return Profile{}, errors.New("clientprofile: executable is not a 64-bit PE image")
	}

	textSect := f.Section(".text")
	rdataSect := f.Section(".rdata")
	dataSect := f.Section(".data")
	if textSect == nil || rdataSect == nil || dataSect == nil {
		return Profile{}, errors.New("clientprofile: PE image missing .text, .rdata, or .data section")
	}

	textMin := opt.ImageBase + uint64(textSect.VirtualAddress)
	textMax := textMin + uint64(textSect.VirtualSize)
	rdataBytes, err := rdataSect.Data()
	if err != nil {
		return Profile{}, fmt.Errorf("clientprofile: read .rdata: %w", err)
	}
	dataBytes, err := dataSect.Data()
	if err != nil {
		return Profile{}, fmt.Errorf("clientprofile: read .data: %w", err)
	}

	sslTable, sslSlots, err := findNearestVTable(rdataBytes, rdataSect.VirtualAddress, opt.ImageBase, textMin, textMax, []byte("ssl_filter_not_destroyed"), 15)
	if err != nil {
		return Profile{}, fmt.Errorf("clientprofile: locate TLS stream table: %w", err)
	}
	streamTable, streamSlots, err := findNearestVTable(rdataBytes, rdataSect.VirtualAddress, opt.ImageBase, textMin, textMax, []byte("cannot_find_SSLFilter"), 10)
	if err != nil {
		return Profile{}, fmt.Errorf("clientprofile: locate byte stream table: %w", err)
	}

	blobKey, err := findStateBlobKey(rdataBytes)
	if err != nil {
		return Profile{}, err
	}
	manifestTable, err := findManifestTable(dataBytes, cmfRaw, cmfName)
	if err != nil {
		return Profile{}, err
	}

	sum := sha256.Sum256(exeBytes)
	var relay RelayBuild
	relay.TimeDateStamp = f.FileHeader.TimeDateStamp
	relay.SizeOfImage = opt.SizeOfImage
	relay.CheckSum = opt.CheckSum
	relay.StreamTable = streamTable
	copy(relay.StreamSlots[:], streamSlots)
	relay.SSLTable = sslTable
	copy(relay.SSLSlots[:], sslSlots)
	// Transport object field layout offsets for the client's stream wrapper.
	relay.SSLPtr = 0x48
	relay.Host = 0x80
	relay.Port = 0x88
	relay.Flag = 0xA8
	relay.SockSet = 0x08
	relay.Sock = 0x18
	relay.StateVFunc = 0x28

	p := Profile{
		Version:  FormatVersion,
		GamePath: gamePath,
		Identity: Identity{
			Size:   int64(len(exeBytes)),
			SHA256: hex.EncodeToString(sum[:]),
		},
		Relay:         relay,
		StateBlobKey:  hex.EncodeToString(blobKey),
		ManifestTable: hex.EncodeToString(manifestTable),
	}
	if err := p.Validate(); err != nil {
		return Profile{}, err
	}
	return p, nil
}

// findNearestVTable locates the closest contiguous table of exactly wantSlots .text pointers near a neutral
// diagnostic string anchor inside .rdata.
func findNearestVTable(rdata []byte, rdataVA uint32, imageBase, textMin, textMax uint64, anchor []byte, wantSlots int) (uint32, []uint32, error) {
	pos := bytes.Index(rdata, anchor)
	if pos < 0 {
		return 0, nil, fmt.Errorf("anchor %q not found in .rdata", string(anchor))
	}
	const radius = 8192
	lo := max(0, (pos-radius)&^7)
	hi := min(len(rdata)&^7, pos+radius)

	bestDist := radius + 1
	bestOff := -1
	var bestSlots []uint32

	for i := lo; i+8 <= hi; {
		ptr := binary.LittleEndian.Uint64(rdata[i : i+8])
		if ptr >= textMin && ptr < textMax {
			j := i
			for j+8 <= hi {
				q := binary.LittleEndian.Uint64(rdata[j : j+8])
				if q < textMin || q >= textMax {
					break
				}
				j += 8
			}
			cnt := (j - i) / 8
			if cnt == wantSlots {
				dist := pos - i
				if dist < 0 {
					dist = -dist
				}
				if dist < bestDist {
					bestDist = dist
					bestOff = i
					slots := make([]uint32, wantSlots)
					for k := range wantSlots {
						q := binary.LittleEndian.Uint64(rdata[i+k*8 : i+(k+1)*8])
						slots[k] = uint32(q - imageBase)
					}
					bestSlots = slots
				}
			}
			i = j
		} else {
			i += 8
		}
	}
	if bestOff < 0 {
		return 0, nil, fmt.Errorf("no %d-slot pointer table found near %q", wantSlots, string(anchor))
	}
	return rdataVA + uint32(bestOff), bestSlots, nil
}

// findStateBlobKey locates the 64-byte high-entropy HMAC key placed immediately after the generic HTTP-method
// diagnostic string in .rdata.
func findStateBlobKey(rdata []byte) ([]byte, error) {
	anchor := []byte("Unhandled Telemetry HTTP method %d")
	pos := bytes.Index(rdata, anchor)
	if pos < 0 {
		return nil, errors.New("clientprofile: state-blob key anchor not found in .rdata")
	}
	start := (pos + len(anchor) + 15) &^ 15
	end := min(len(rdata)-jamhandshake.StateBlobKeySize, pos+512)
	for off := start; off <= end; off += 16 {
		blk := rdata[off : off+jamhandshake.StateBlobKeySize]
		if uniqueBytes(blk) >= 40 && bytes.Count(blk, []byte{0}) <= 4 {
			return append([]byte(nil), blk...), nil
		}
	}
	return nil, errors.New("clientprofile: 64-byte state-blob key not found near anchor")
}

// findManifestTable scans 16-byte-aligned high-entropy 512-byte blocks in .data and verifies each candidate
// directly against the user's own local CMF manifest.
func findManifestTable(dataSection, cmfRaw []byte, cmfName string) ([]byte, error) {
	if len(dataSection) < casc.ManifestTableSize {
		return nil, errors.New("clientprofile: .data section is too small")
	}
	limit := len(dataSection) - casc.ManifestTableSize
	for off := 0; off <= limit; off += 16 {
		blk := dataSection[off : off+casc.ManifestTableSize]
		if bytes.Count(blk[:16], []byte{0}) > 1 || uniqueBytes(blk[:16]) < 12 {
			continue
		}
		if bytes.Count(blk, []byte{0}) > 12 || uniqueBytes(blk) < 180 {
			continue
		}
		if casc.VerifyCMFTable(cmfRaw, cmfName, blk) {
			return append([]byte(nil), blk...), nil
		}
	}
	return nil, errors.New("clientprofile: could not locate manifest table matching local installation")
}

func uniqueBytes(b []byte) int {
	var seen [256]bool
	n := 0
	for _, x := range b {
		if !seen[x] {
			seen[x] = true
			n++
		}
	}
	return n
}
