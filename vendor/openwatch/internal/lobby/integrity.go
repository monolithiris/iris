// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"openwatch/internal/jamcodec"
)

// Integrity modes for built-in client integrity checks (docs/INTEGRITY.md).
const (
	IntegrityOff     = "off"
	IntegrityLog     = "log"
	IntegrityEnforce = "enforce"
)

// Default and minimum polling intervals for built-in client integrity scans.
const (
	// DefaultIntegrityPollInterval is how often an integrity-enabled server polls consented sessions.
	DefaultIntegrityPollInterval = 60 * time.Second
	// MinIntegrityPollInterval is the shortest polling interval accepted by server configuration.
	MinIntegrityPollInterval = 5 * time.Second
)

// WindowRule describes one client window check sent in 38300 command 3.
// Window scanning always operates in hash-only mode (flag = 1); raw window titles are never requested or stored.
type WindowRule struct {
	Class   string // UTF-16LE window class match text; empty matches any class
	Title   string // UTF-16LE window title match text; empty matches any title
	MaxHits uint32 // maximum triggers before client pauses this rule (default 1)
}

// IntegritySnapshot is a thread-safe summary of one session's integrity consent, probes, and detections for the admin API.
type IntegritySnapshot struct {
	Account         string    `json:"account"`
	ConnID          int       `json:"conn_id"`
	ConsentDigest   string    `json:"consent_digest,omitempty"`
	Consented       bool      `json:"consented"`
	OwnDLLSHA256    string    `json:"own_dll_sha256,omitempty"`
	OwnDLLVerified  bool      `json:"own_dll_verified,omitempty"`
	ProbesSent      int       `json:"probes_sent"`
	Detections      int       `json:"detections"`
	LastDetection   string    `json:"last_detection,omitempty"`
	LastDetectionAt time.Time `json:"last_detection_at,omitzero"`
}

type integrityState struct {
	mu              sync.Mutex
	consentDigest   string
	ownDLLSHA256    string
	ownDLLVerified  bool
	probesSent      int
	detections      int
	lastDetection   string
	lastDetectionAt time.Time
	enforced        bool
}

// IntegrityEnabled reports whether active integrity probing and report handling are turned on ("log" or "enforce").
func (s Settings) IntegrityEnabled() bool {
	return s.IntegrityMode == IntegrityLog || s.IntegrityMode == IntegrityEnforce
}

// Integrity reports (38201) are reduced before anything is persisted so the server keeps only what the check needs
// (docs/INTEGRITY.md). Any name that is neither a known release module nor on IntegrityDenylist becomes an 8-byte
// keyed HMAC id derived from an ephemeral in-memory key (Settings.IntegrityKey) rotated each UTC month.
// Window scanning is unconditionally hash-only; raw class and title strings are always removed before storage.

// integrityID returns a monthly-rotated 8-byte hex HMAC identifier for value under key.
func integrityID(key []byte, now time.Time, value string) string {
	month := hmac.New(sha256.New, key)
	month.Write([]byte(now.UTC().Format("2006-01")))
	id := hmac.New(sha256.New, month.Sum(nil))
	id.Write([]byte(value))
	return hex.EncodeToString(id.Sum(nil)[:8])
}

// scrubUserPath removes OS user profile directory prefixes (such as <drive>:\Users\<name>\ or /home/<name>/) so local
// account names never leak into diagnostics or logs.
func scrubUserPath(p string) string {
	if p == "" {
		return ""
	}
	norm := strings.ReplaceAll(p, `\`, "/")
	lower := strings.ToLower(norm)
	for _, marker := range []string{"/users/", "/documents and settings/", "/home/"} {
		idx := strings.Index(lower, marker)
		if idx < 0 {
			continue
		}
		after := idx + len(marker)
		rest := norm[after:]
		slash := strings.IndexByte(rest, '/')
		var tail string
		if slash >= 0 {
			tail = rest[slash:]
		}
		if strings.Contains(p, `\`) {
			return "<user>" + strings.ReplaceAll(tail, "/", `\`)
		}
		return "<user>" + tail
	}
	return p
}

// moduleLocation classifies the folder category of a module path without retaining the path itself.
func moduleLocation(path string) string {
	return moduleLocationIn(path, "")
}

func moduleLocationIn(path, gameDir string) string {
	p := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(path), "/", `\`))
	if p == "" {
		return ""
	}
	if gd := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(gameDir), "/", `\`)); gd != "" {
		gd = strings.TrimRight(gd, `\`)
		if p == gd || strings.HasPrefix(p, gd+`\`) {
			return "game-dir"
		}
	}
	switch {
	case strings.Contains(p, `\_retail_\`), strings.Contains(p, `\data\casc\`):
		return "game-dir"
	case strings.Contains(p, `\windows\`):
		return "windows"
	case strings.Contains(p, `\program files`):
		return "program-files"
	case strings.Contains(p, `\users\`), strings.Contains(p, `\documents and settings\`), strings.Contains(p, `\home\`):
		return "user-profile"
	}
	return "other"
}

// keepName returns name verbatim when it is a known release/game module or on IntegrityDenylist, else an ephemeral id.
func (s Settings) keepName(name string, keep []string, now time.Time) (string, bool) {
	if name == "" || slices.Contains(keep, name) || slices.Contains(s.IntegrityDenylist, name) {
		return name, true
	}
	return integrityID(s.IntegrityKey, now, name), false
}

// sanitizeModule replaces a module report's full paths with base names (or keyed ids) and a coarse folder category.
func (s Settings) sanitizeModule(mod jamcodec.Message, keep []string, now time.Time) {
	if mod == nil {
		return
	}
	if dll, ok := mod["dllPath"].(string); ok {
		delete(mod, "dllPath")
		mod["dllLocation"] = moduleLocationIn(dll, s.IntegrityGameDir)
		if name, kept := s.keepName(strings.ToLower(winBaseName(dll)), keep, now); kept {
			mod["dllFile"] = name
		} else {
			mod["dllId"] = name
		}
	}
	if pdb, ok := mod["pdbPath"].(string); ok {
		delete(mod, "pdbPath")
		if name, kept := s.keepName(strings.ToLower(winBaseName(pdb)), keep, now); kept {
			mod["pdbFile"] = name
		} else {
			mod["pdbId"] = name
		}
	}
}

// sanitizeIntegrityBlob strips personal and extraneous fields from a decoded 38201 report before persistence.
// Window reports are always handled in hash-only mode: raw class and title strings are unconditionally deleted.
func (s Settings) sanitizeIntegrityBlob(m jamcodec.Message, keep []string, now time.Time) {
	if raw, ok := m["raw"].(string); ok {
		delete(m, "raw")
		m["rawBytes"] = len(raw) / 2
	}
	switch m["kind"] {
	case "module":
		s.sanitizeModule(m, keep, now)
	case "file":
		mod, _ := m["module"].(jamcodec.Message)
		s.sanitizeModule(mod, keep, now)
		delete(m, "tail")
	case "window":
		class, _ := m["class"].(string)
		title, _ := m["title"].(string)
		delete(m, "class")
		delete(m, "title")
		m["id"] = integrityID(s.IntegrityKey, now, class+"\x00"+title)
	case "handles":
		names, _ := m["strings"].([]string)
		delete(m, "strings")
		delete(m, "pid")
		if len(names) > MaxIntegrityHandleNames {
			names = names[:MaxIntegrityHandleNames]
			m["truncated"] = true
		}
		detections := []string{}
		ids := []string{}
		seenDet := make(map[string]struct{}, len(s.IntegrityDenylist))
		seenID := make(map[string]struct{}, len(names))
		for _, n := range names {
			base := strings.ToLower(winBaseName(n))
			if base == "" {
				continue
			}
			if slices.Contains(s.IntegrityDenylist, base) {
				if _, dup := seenDet[base]; !dup {
					seenDet[base] = struct{}{}
					detections = append(detections, base)
				}
				continue
			}
			id := integrityID(s.IntegrityKey, now, base)
			if _, dup := seenID[id]; !dup {
				seenID[id] = struct{}{}
				ids = append(ids, id)
			}
		}
		m["detections"] = detections
		m["others"] = len(ids)
		m["otherIds"] = ids
	default:
		if _, decoded := m["error"]; !decoded {
			for k := range m {
				delete(m, k)
			}
			m["error"] = "no blob"
		}
	}
}

// MaxIntegrityLinesPerDay caps ordinary integrity reports stored per account per UTC day;
// MaxIntegrityDetectionsPerDay caps detections per account per UTC day.
const (
	MaxIntegrityLinesPerDay      = 5000
	MaxIntegrityDetectionsPerDay = 200
	MaxIntegrityHandleNames      = 256
)

type integrityBudget struct {
	mu     sync.Mutex
	day    string
	counts map[string]*[2]int // account: [0]=ordinary, [1]=detections
}

// hasIntegrityBudget reports whether account still has daily budget left for either ordinary reports or detections.
// Called before expensive blob decoding/HMAC sanitization so exhausted accounts cannot burn CPU.
func (s *Server) hasIntegrityBudget(account string, now time.Time) bool {
	if account == "" {
		return false
	}
	b := &s.integrity
	b.mu.Lock()
	defer b.mu.Unlock()
	if day := now.UTC().Format(time.DateOnly); day != b.day || b.counts == nil {
		return true
	}
	c := b.counts[account]
	if c == nil {
		return true
	}
	return c[0] < MaxIntegrityLinesPerDay || c[1] < MaxIntegrityDetectionsPerDay
}

// takeIntegrityLine enforces per-account daily storage budgets; reports without an authenticated account are dropped.
func (s *Server) takeIntegrityLine(account string, detection bool, now time.Time) bool {
	if account == "" {
		return false
	}
	b := &s.integrity
	b.mu.Lock()
	defer b.mu.Unlock()
	if day := now.UTC().Format(time.DateOnly); day != b.day || b.counts == nil {
		b.day, b.counts = day, map[string]*[2]int{}
	}
	c := b.counts[account]
	if c == nil {
		c = &[2]int{}
		b.counts[account] = c
	}
	kind, most, what := 0, MaxIntegrityLinesPerDay, "integrity reports"
	if detection {
		kind, most, what = 1, MaxIntegrityDetectionsPerDay, "integrity detections"
	}
	c[kind]++
	if c[kind] > most {
		if c[kind] == most+1 {
			s.log().Warnf("[!] %d %s of %s today: its further ones are dropped until tomorrow", most, what, account)
		}
		return false
	}
	return true
}

// integrityDetection reports whether a decoded integrity message represents a confirmed detection.
func integrityDetection(id uint32, value any, s Settings) bool {
	_, ok := integrityDetectionReason(id, value, s)
	return ok
}

// integritySelfTest reports whether a 38202 integrityCheck report is a known benign randomized client self-test
// (check 115, code 0 or 2) rather than a tamper detection.
func integritySelfTest(m jamcodec.Message) bool {
	if m == nil {
		return false
	}
	checkID, okCheck := jamcodec.Uint(m["check"])
	codeID, okCode := jamcodec.Uint(m["code"])
	return okCheck && okCode && checkID == 115 && (codeID == 0 || codeID == 2)
}

// integrityDetectionReason classifies whether a decoded integrity message is a confirmed detection and returns a short
// machine-readable reason when true.
func integrityDetectionReason(id uint32, value any, s Settings) (string, bool) {
	probing := s.IntegrityEnabled() && s.IntegrityPollInterval > 0
	if id == 38202 {
		if !probing {
			return "", false
		}
		if m, ok := value.(jamcodec.Message); ok {
			if integritySelfTest(m) {
				return "", false
			}
			if kind, ok := m["checkKind"].(string); ok && kind != "" {
				return "integrity_check:" + kind, true
			}
			if checkID, ok := jamcodec.Uint(m["check"]); ok {
				return fmt.Sprintf("integrity_check:%d", checkID), true
			}
		}
		return "integrity_check", true
	}
	m, ok := value.(jamcodec.Message)
	if id != 38201 || !ok {
		return "", false
	}
	if m["impersonation"] == true {
		return "module_impersonation", true
	}
	if mod, ok := m["module"].(jamcodec.Message); ok && mod["impersonation"] == true {
		return "module_impersonation", true
	}
	if m["kind"] == "file" && probing {
		return "file_mismatch", true
	}
	if d, ok := m["detections"].([]string); ok && len(d) > 0 {
		return "handle_denylist:" + d[0], true
	}
	if m["kind"] == "window" && probing && len(s.IntegrityWindowRules) > 0 {
		return "window_rule_hit", true
	}
	return "", false
}
