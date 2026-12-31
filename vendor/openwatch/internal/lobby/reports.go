// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math/bits"
	"strings"
	"time"
	"unicode/utf16"

	"openwatch/internal/accounts"
	"openwatch/internal/jamcodec"
	"openwatch/internal/telemetry"
)

// PlayerReport holds the client fields kept for moderation.
type PlayerReport struct {
	Target   uint64 `json:"target"`
	Category int32  `json:"category"`
	Reason   string `json:"reason,omitempty"`
	Context  string `json:"context,omitempty"`
}

// RecordPlayerReport queues a report from the authenticated account. The caller holds the state lock.
func (s *Server) RecordPlayerReport(reporter *accounts.Account, report PlayerReport) {
	if s.PlayerReports == nil {
		return
	}
	const maxReportsPerDay = 32
	now := s.Now().UTC()
	if day := now.Format(time.DateOnly); day != s.playerReportsDay {
		s.playerReportsDay = day
		s.playerReportCount = make(map[uint64]int)
	}
	if s.playerReportCount[reporter.ID] >= maxReportsPerDay {
		return
	}
	s.playerReportCount[reporter.ID]++
	s.PlayerReports.Add(telemetry.Report{Time: now, Source: "lobby", Account: reporter.Name, Name: "reportPlayer", ID: 27009, Value: report})
}

// reportNames maps known client telemetry report message IDs to friendly names and field renames.
// Unlisted reports and unnamed fields keep their numeric IDs and wire offsets.
var reportNames = map[uint32]struct {
	name   string
	fields map[string]string
}{
	// Console runCommand arguments joined with spaces.
	38200: {"runCommand", map[string]string{"+0x78": "command"}},
	// Integrity check hit message.
	38202: {"integrityCheck", map[string]string{"+0x78": "check", "+0x7C": "code", "+0x80": "value"}},
	// Client reply to 20819; the server never sends 20819 (docs/INTEGRITY.md).
	38203: {"answer20819", nil},
	// Played voice line pairs (voice set and voice line GUIDs).
	39200: {"voiceLines", map[string]string{"+0x78": "entries", "+0x0": "voiceSet", "+0x8": "voiceLine"}},
	// Store screen visit event.
	39201: {"purchaseScreen", nil},
	// Data-center latency ping results.
	35600: {"pingResults", nil},
	// Screen visibility timing entries (start, end, screen ID).
	58400: {"screenTime", map[string]string{"+0x78": "screens", "+0x0": "start", "+0x8": "end", "+0x10": "screen"}},
}

// integrityCheckKinds maps known 38202 check identifiers to neutral category labels.
var integrityCheckKinds = map[uint64]string{
	3:   "memoryScan",
	4:   "memoryScan",
	5:   "memoryScan",
	6:   "memoryScan",
	7:   "memoryScan",
	171: "moduleCompare",
	172: "regionClone",
	301: "moduleCompare",
}

// reportName returns the friendly name of a telemetry report and its value with known fields renamed.
func reportName(id uint32, value jamcodec.Message) (string, any) {
	if id == 38201 {
		return "integrityBlob", decode38201(value)
	}
	n := reportNames[id]
	if n.fields == nil {
		return n.name, value
	}
	return n.name, renameFields(value, n.fields)
}

// integrityReport identifies client integrity/attestation report IDs routed separately from standard telemetry.
func integrityReport(id uint32) bool { return id == 38201 || id == 38202 || id == 38203 }

// decodeTelemetryReport decodes, tags, and sanitizes a client telemetry or integrity report.
func (s *Session) decodeTelemetryReport(id uint32, value jamcodec.Message) (string, any) {
	name, decoded := reportName(id, value)
	m, ok := decoded.(jamcodec.Message)
	if !ok {
		return name, decoded
	}
	var settings Settings
	var known []ModuleStamp
	now := time.Now()
	if s.Server != nil {
		settings, known = s.Server.Settings, s.Server.KnownModules
		now = s.Server.Now()
	}
	switch id {
	case 38201:
		var mod jamcodec.Message
		switch m["kind"] {
		case "module":
			mod = m
		case "file":
			mod, _ = m["module"].(jamcodec.Message)
		}
		if mod != nil {
			if release, impersonation := tagReleaseModule(known, mod); release != nil {
				m["release"] = release
			} else if impersonation {
				m["impersonation"] = true
			}
		}
		keep := []string{defaultOwnDLLName, "openwatch.pdb"}
		for _, stamp := range known {
			keep = append(keep, stamp.Name)
		}
		settings.sanitizeIntegrityBlob(m, keep, now)
	case 38202:
		if integritySelfTest(m) {
			m["checkKind"] = "selfTest"
			m["selfTest"] = true
		} else if checkID, ok := jamcodec.Uint(m["check"]); ok {
			if kind, known := integrityCheckKinds[checkID]; known {
				m["checkKind"] = kind
			}
		}
	}
	return name, m
}

func renameFields(v any, names map[string]string) any {
	switch x := v.(type) {
	case jamcodec.Message:
		out := make(jamcodec.Message, len(x))
		for k, item := range x {
			if n, ok := names[k]; ok {
				k = n
			}
			out[k] = renameFields(item, names)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = renameFields(item, names)
		}
		return out
	}
	return v
}

// decode38201 unscrambles and parses a 38201 integrity blob, returning an error summary on malformed payloads.
// Wire format: 4-byte little-endian seed followed by 32-bit word feedback XOR stream over [type(1), subtype(1),
// payloadLen(4), payload(payloadLen)]; trailing bytes beyond the last full 32-bit word are unmasked.
func decode38201(value jamcodec.Message) any {
	if _, ok := value["+0x78"]; !ok {
		return value
	}
	raw := jamcodec.BytesAt(value, "+0x78")
	if len(raw) < 10 {
		return jamcodec.Message{"raw": hex.EncodeToString(raw), "error": "short blob"}
	}
	buf := make([]byte, len(raw))
	copy(buf, raw)
	state := binary.LittleEndian.Uint32(buf[:4])
	for off := 4; off+4 <= len(buf); off += 4 {
		state = bits.RotateLeft32(state, 1)
		ct := binary.LittleEndian.Uint32(buf[off : off+4])
		binary.LittleEndian.PutUint32(buf[off:off+4], ct^state)
		state ^= bits.RotateLeft32(ct, 5)
	}

	seed := binary.LittleEndian.Uint32(buf[0:4])
	typ, sub := buf[4], buf[5]
	payloadLen := binary.LittleEndian.Uint32(buf[6:10])
	if uint64(payloadLen) != uint64(len(buf)-10) {
		return jamcodec.Message{
			"seed":       seed,
			"type":       typ,
			"subtype":    sub,
			"payloadLen": payloadLen,
			"raw":        hex.EncodeToString(raw),
			"error":      "length mismatch",
		}
	}

	payload := buf[10:]
	var out jamcodec.Message
	var err error
	switch {
	case typ == 1 && sub == 3:
		out, err = decode38201Module(payload)
	case typ == 2 && sub == 1:
		out, err = decode38201Window(payload)
	case typ == 3 && sub == 1:
		out, err = decode38201File(payload)
	case typ == 4 && sub == 1:
		out, err = decode38201Handles(payload)
	default:
		err = errors.New("unknown type")
	}
	if err != nil {
		return jamcodec.Message{
			"seed":    seed,
			"type":    typ,
			"subtype": sub,
			"raw":     hex.EncodeToString(payload),
			"error":   err.Error(),
		}
	}
	out["seed"] = seed
	out["type"] = typ
	out["subtype"] = sub
	return out
}

// decode38201Module parses a Type (1,3) PE module metadata payload:
// 72-byte header, up to 32 16-byte section entries, UTF-16LE DLL path, and ASCII PDB path.
func decode38201Module(p []byte) (jamcodec.Message, error) {
	if len(p) < 72 {
		return nil, errors.New("short module payload")
	}
	nSec := p[0]
	stored := int(nSec)
	if stored > 32 {
		stored = 32
	}
	dllPathBytes := binary.LittleEndian.Uint32(p[59:63])
	pdbPathBytes := binary.LittleEndian.Uint32(p[63:67])
	secEnd := uint64(72) + uint64(stored)*16
	if secEnd > uint64(len(p)) || uint64(dllPathBytes) > uint64(len(p))-secEnd || uint64(pdbPathBytes) > uint64(len(p))-secEnd-uint64(dllPathBytes) {
		return nil, errors.New("truncated module payload")
	}
	sections := make([]jamcodec.Message, stored)
	for i := 0; i < stored; i++ {
		off := 72 + i*16
		sections[i] = jamcodec.Message{
			"name":            strings.TrimRight(string(p[off:off+8]), "\x00"),
			"virtualSize":     binary.LittleEndian.Uint32(p[off+8 : off+12]),
			"characteristics": binary.LittleEndian.Uint32(p[off+12 : off+16]),
		}
	}
	dllStart := int(secEnd)
	pdbStart := dllStart + int(dllPathBytes)
	return jamcodec.Message{
		"kind":           "module",
		"sectionsCount":  nSec,
		"majorLinker":    p[1],
		"minorLinker":    p[2],
		"machine":        binary.LittleEndian.Uint16(p[3:5]),
		"dataDirMask":    binary.LittleEndian.Uint16(p[5:7]),
		"timeDateStamp":  binary.LittleEndian.Uint32(p[7:11]),
		"sizeOfImage":    binary.LittleEndian.Uint32(p[11:15]),
		"checkSum":       binary.LittleEndian.Uint32(p[15:19]),
		"entryHash":      binary.LittleEndian.Uint64(p[19:27]),
		"entryBytes":     hex.EncodeToString(p[27:59]),
		"pdbCheckStatus": p[71],
		"sections":       sections,
		"dllPath":        decodeUTF16LE(p[dllStart:pdbStart]),
		"pdbPath":        strings.TrimRight(string(p[pdbStart:pdbStart+int(pdbPathBytes)]), "\x00"),
	}, nil
}

// decode38201Window parses a Type (2,1) window rule hit payload: two length-prefixed UTF-16LE strings.
func decode38201Window(p []byte) (jamcodec.Message, error) {
	if len(p) < 8 {
		return nil, errors.New("short window payload")
	}
	s1 := binary.LittleEndian.Uint32(p[0:4])
	s2 := binary.LittleEndian.Uint32(p[4:8])
	if uint64(s1) > uint64(len(p)-8) || uint64(s2) > uint64(len(p)-8)-uint64(s1) {
		return nil, errors.New("truncated window payload")
	}
	mid := 8 + int(s1)
	return jamcodec.Message{
		"kind":  "window",
		"class": decodeUTF16LE(p[8:mid]),
		"title": decodeUTF16LE(p[mid : mid+int(s2)]),
	}, nil
}

// decode38201File parses a Type (3,1) module-vs-file comparison payload emitted when non-writable sections differ
// from the mapped on-disk image: 8-byte summary header, 32-byte length-prefixed diff runs, and an optional tail
// holding either an embedded Type (1,3) target module or a 28-byte virtual memory region descriptor.
func decode38201File(p []byte) (jamcodec.Message, error) {
	if len(p) < 40 {
		return nil, errors.New("short file payload")
	}
	hasEmbedded := p[5] != 0
	tailBytes := int(binary.LittleEndian.Uint16(p[6:8]))
	tail := p[40:]
	if tailBytes > len(tail) {
		return nil, errors.New("truncated file tail")
	}
	tail = tail[:tailBytes]

	out := jamcodec.Message{
		"kind":              "file",
		"followedRuns":      p[0],
		"plainRuns":         p[1],
		"differingBytes":    binary.LittleEndian.Uint16(p[2:4]),
		"targetRegions":     p[4],
		"hasEmbeddedModule": hasEmbedded,
		"plainRunBytes":     hexRuns(p[8:40]),
	}
	if hasEmbedded {
		if len(tail) < 10 || tail[4] != 1 || tail[5] != 3 {
			return nil, errors.New("bad embedded module header")
		}
		embLen := binary.LittleEndian.Uint32(tail[6:10])
		if uint64(embLen) > uint64(len(tail)-10) {
			return nil, errors.New("truncated embedded module")
		}
		mod, err := decode38201Module(tail[10 : 10+int(embLen)])
		if err != nil {
			return nil, err
		}
		out["module"] = mod
	} else if len(tail) == 28 {
		out["regionSize"] = binary.LittleEndian.Uint32(tail[0:4])
		out["regionProtect"] = binary.LittleEndian.Uint32(tail[4:8])
		out["regionAllocationProtect"] = binary.LittleEndian.Uint32(tail[8:12])
		out["allocationStart"] = hex.EncodeToString(tail[12:28])
	} else if len(tail) > 0 {
		out["tail"] = hex.EncodeToString(tail)
	}
	return out, nil
}

// decode38201Handles parses a Type (4,1) external handle scan payload: 32-byte header followed by NUL-separated UTF-16LE strings.
func decode38201Handles(p []byte) (jamcodec.Message, error) {
	if len(p) < 32 {
		return nil, errors.New("short handles payload")
	}
	all := decodeUTF16LEStrings(p[32:])
	truncated := len(all) > MaxIntegrityHandleNames
	if truncated {
		all = all[:MaxIntegrityHandleNames]
	}
	msg := jamcodec.Message{
		"kind":     "handles",
		"pid":      binary.LittleEndian.Uint32(p[0:4]),
		"delta1Us": int64(binary.LittleEndian.Uint64(p[4:12])),
		"delta2Us": int64(binary.LittleEndian.Uint64(p[12:20])),
		"field1E":  binary.LittleEndian.Uint32(p[20:24]),
		"field22":  binary.LittleEndian.Uint32(p[24:28]),
		"field26":  binary.LittleEndian.Uint32(p[28:32]),
		"strings":  all,
	}
	if truncated {
		msg["truncated"] = true
	}
	return msg, nil
}

// hexRuns decodes length-prefixed byte runs from b until a zero length or end of slice.
func hexRuns(b []byte) []string {
	out := []string{}
	for i := 0; i < len(b); {
		n := int(b[i])
		if n == 0 || i+1+n > len(b) {
			break
		}
		out = append(out, hex.EncodeToString(b[i+1:i+1+n]))
		i += 1 + n
	}
	return out
}

func decodeUTF16LE(b []byte) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		v := binary.LittleEndian.Uint16(b[i : i+2])
		if v == 0 {
			break
		}
		u = append(u, v)
	}
	return string(utf16.Decode(u))
}

func decodeUTF16LEStrings(b []byte) []string {
	out := []string{}
	for off := 0; off+2 <= len(b); {
		end := off
		for end+2 <= len(b) && (b[end] != 0 || b[end+1] != 0) {
			end += 2
		}
		s := decodeUTF16LE(b[off:end])
		if s == "" && end == off {
			break
		}
		out = append(out, s)
		off = end + 2
	}
	return out
}
