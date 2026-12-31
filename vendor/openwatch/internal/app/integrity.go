// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"openwatch/internal/admin"
	"openwatch/internal/cleanpolicy"
	"openwatch/internal/game/aimstat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/lobby"
	"openwatch/internal/logx"
	"openwatch/internal/paths"
	"openwatch/internal/signon"
	"openwatch/internal/telemetry"
)

// Sanitized integrity reports are stored beside the server log in a private daily folder (mode 0700 / files 0600),
// capped at integrityDays days and integrityMB MB plus a 25% reserve for confirmed detections (docs/INTEGRITY.md).
const (
	integrityDir  = "integrity"
	integrityDays = 30
	integrityMB   = 64
)

func integrityFolder(p paths.Paths) string {
	return filepath.Join(filepath.Dir(p.LogFile), integrityDir)
}

// resolveIntegrity validates and normalizes integrity settings in cfg.
// Hosted servers default to enforce mode unless explicitly overridden with --integrity=log or --integrity=off.
func resolveIntegrity(cfg Config) (Config, error) {
	cfg.IntegrityMode = strings.ToLower(strings.TrimSpace(cfg.IntegrityMode))
	if cfg.IntegrityMode == "" {
		if cfg.Hosting {
			cfg.IntegrityMode = lobby.IntegrityEnforce
		} else {
			cfg.IntegrityMode = lobby.IntegrityOff
		}
	}
	switch cfg.IntegrityMode {
	case lobby.IntegrityOff, lobby.IntegrityLog, lobby.IntegrityEnforce:
	default:
		return cfg, fmt.Errorf("integrity mode %q: use off, log or enforce", cfg.IntegrityMode)
	}
	if len(cfg.IntegrityDenylist) > 0 {
		clean := make([]string, 0, len(cfg.IntegrityDenylist))
		for _, item := range cfg.IntegrityDenylist {
			item = strings.ToLower(strings.TrimSpace(filepath.Base(strings.ReplaceAll(item, `\`, "/"))))
			if item != "" && item != "." && item != "/" && !slices.Contains(clean, item) {
				clean = append(clean, item)
			}
		}
		cfg.IntegrityDenylist = clean
	}
	if cfg.IntegrityHandles && len(cfg.IntegrityDenylist) == 0 {
		return cfg, errors.New("--integrity-handles requires --integrity-denylist")
	}
	if cfg.IntegrityMode != lobby.IntegrityOff {
		if cfg.IntegrityPoll == 0 {
			cfg.IntegrityPoll = lobby.DefaultIntegrityPollInterval
		}
		if cfg.IntegrityPoll < lobby.MinIntegrityPollInterval {
			return cfg, fmt.Errorf("integrity poll %v: must be at least %v", cfg.IntegrityPoll, lobby.MinIntegrityPollInterval)
		}
	} else if cfg.IntegrityPoll < 0 {
		return cfg, fmt.Errorf("integrity poll %v: must not be negative", cfg.IntegrityPoll)
	}
	return cfg, nil
}

// openIntegrity opens the private daily log for sanitized integrity reports.
func openIntegrity(p paths.Paths, log logx.Logger) (*telemetry.Log, error) {
	full := func(day string) {
		log.Warnf("[!] The integrity reports of %s reached %d MB: until the next day only detections are kept", day, integrityMB)
	}
	return telemetry.OpenKept(integrityFolder(p), "integrity", telemetry.Kept{
		MaxAge:   integrityDays * 24 * time.Hour,
		MaxBytes: integrityMB << 20,
		Full:     full,
	}, time.Now)
}

func buildIntegrityDisclosure(cfg Config, hasCleanPolicy bool, policyHash string) *signon.IntegrityDisclosure {
	if cfg.IntegrityMode == "" || cfg.IntegrityMode == lobby.IntegrityOff {
		return nil
	}
	poll := cfg.IntegrityPoll
	if poll <= 0 {
		poll = lobby.DefaultIntegrityPollInterval
	}
	d := &signon.IntegrityDisclosure{
		Version: signon.IntegrityDisclosureVersion,
		Mode:    cfg.IntegrityMode,
		Scope: signon.IntegrityScope{
			CleanInstall: hasCleanPolicy,
			Modules:      true,
			FileCompare:  true,
			MemoryChecks: true,
			Attestation:  true,
			Handles:      cfg.IntegrityHandles && len(cfg.IntegrityDenylist) > 0,
			WindowHashes: len(cfg.IntegrityWindowRules) > 0,
		},
		PollSeconds:   int(poll.Seconds()),
		RetentionDays: integrityDays,
		PolicyHash:    policyHash,
	}
	d.Digest = d.ComputeDigest()
	return d
}

// lookupIntegrityConsent resolves verified player consent for account/cid.
// Remote joined accounts MUST have an active signon session whose consented digest matches expectedDigest.
func (srv *Server) lookupIntegrityConsent(expectedDigest string) func(account string, cid uint64) (string, string, bool) {
	return func(account string, cid uint64) (string, string, bool) {
		if srv.store != nil {
			if c, ok := srv.store.IntegrityConsent(cid); ok && c.Digest == expectedDigest {
				return c.Digest, c.OwnDLLSHA256, true
			}
		}
		if srv.signon != nil {
			if digest, ownDLL, ok := srv.signon.IntegrityConsent(account); ok && digest == expectedDigest {
				return digest, ownDLL, true
			}
			if srv.signon.HasSession(account) {
				return "", "", false
			}
		}
		// Local single-PC server (non-hosting): the operator started this server with --integrity on their own machine.
		if !srv.cfg.Hosting && srv.store != nil {
			host := srv.store.ReferralHost(cid)
			if host == "" || host == Loopback {
				return expectedDigest, "", true
			}
		}
		return "", "", false
	}
}

// enforceIntegrity kicks a session on a confirmed integrity detection when IntegrityMode is "enforce".
// It never automatically bans or permanently sanctions accounts; every kick is appended to the audit log.
func (srv *Server) enforceIntegrity(sess *lobby.Session, reason string) {
	acc := sess.Account()
	if acc == nil {
		sess.Kick(guidname.TextKickedByAdmin)
		return
	}
	srv.log.Warnf("[integrity] Enforcing kick on %s: %s", acc.Name, reason)
	if srv.security != nil {
		if err := srv.security.record("integrity", "integrity.kick", map[string]string{"name": acc.Name, "reason": reason}); err != nil {
			srv.log.Warnf("[integrity] Audit record failed for kick on %s: %v", acc.Name, err)
		}
	}
	srv.kick(acc.Name, guidname.TextKickedByAdmin)
}

// updateIntegrityPolicyHash populates PolicyHash on the active signon disclosure once the clean policy is ready.
func (srv *Server) updateIntegrityPolicyHash() {
	if srv.policy == nil || !srv.policy.Available() || srv.signon == nil {
		return
	}
	go func() {
		raw, err := srv.policy.Bytes()
		if err != nil || len(raw) == 0 {
			return
		}
		srv.signon.SetIntegrityPolicyHash(cleanpolicy.PolicySHA256(raw))
	}()
}

type integrityModuleRow struct {
	Name   string `json:"name"`
	Role   string `json:"role"`
	Commit string `json:"commit,omitempty"`
	SHA256 string `json:"sha256"`
}

type integrityStatusReply struct {
	Mode              string                      `json:"mode"`
	Enabled           bool                        `json:"enabled"`
	PollSeconds       int                         `json:"poll_seconds,omitempty"`
	StrictDLL         bool                        `json:"strict_dll"`
	Handles           bool                        `json:"handles"`
	DenylistCount     int                         `json:"denylist_count"`
	WindowRuleCount   int                         `json:"window_rule_count"`
	WindowHashOnly    bool                        `json:"window_hash_only"`
	RetentionDays     int                         `json:"retention_days"`
	MaxMB             int                         `json:"max_mb"`
	LogDir            string                      `json:"log_dir,omitempty"`
	Disclosure        *signon.IntegrityDisclosure `json:"disclosure,omitempty"`
	KnownModules      []integrityModuleRow        `json:"known_modules"`
	ConnectedSessions int                         `json:"connected_sessions"`
	ConsentedSessions int                         `json:"consented_sessions"`
	ActiveDetections  int                         `json:"active_detections"`
}

type integritySessionsReply struct {
	Mode     string                    `json:"mode"`
	Sessions []lobby.IntegritySnapshot `json:"sessions"`
}

type integrityDetectionRow struct {
	File    string          `json:"file"`
	Time    string          `json:"time"`
	Account string          `json:"account"`
	Name    string          `json:"name,omitempty"`
	ID      uint32          `json:"id,omitempty"`
	Value   json.RawMessage `json:"value"`
}

type integrityDetectionsReply struct {
	Detections []integrityDetectionRow `json:"detections"`
}

type aimStatsMatchRow struct {
	File    string            `json:"file"`
	Time    string            `json:"time"`
	Match   string            `json:"match"`
	Review  bool              `json:"review"`
	Players []aimstat.Summary `json:"players"`
}

type aimStatsRecentReply struct {
	Matches []aimStatsMatchRow `json:"matches"`
}

// registerIntegrityActs registers the audited integrity and aim-statistics inspection acts on the admin surface.
func (srv *Server) registerIntegrityActs(a *admin.Server) {
	a.HandleAudited("integrity.status", func(map[string]string) (any, error) {
		mode := srv.cfg.IntegrityMode
		if mode == "" {
			mode = lobby.IntegrityOff
		}
		reply := integrityStatusReply{
			Mode:            mode,
			Enabled:         mode == lobby.IntegrityLog || mode == lobby.IntegrityEnforce,
			StrictDLL:       srv.cfg.IntegrityStrictDLL,
			Handles:         srv.cfg.IntegrityHandles,
			DenylistCount:   len(srv.cfg.IntegrityDenylist),
			WindowRuleCount: len(srv.cfg.IntegrityWindowRules),
			WindowHashOnly:  true,
			RetentionDays:   integrityDays,
			MaxMB:           integrityMB,
			LogDir:          srv.integrityDir,
			KnownModules:    []integrityModuleRow{},
		}
		if reply.Enabled && srv.cfg.IntegrityPoll > 0 {
			reply.PollSeconds = int(srv.cfg.IntegrityPoll.Seconds())
		}
		if srv.signon != nil {
			reply.Disclosure = srv.signon.Integrity()
		}
		if srv.lobby != nil {
			for _, m := range srv.lobby.KnownModules {
				reply.KnownModules = append(reply.KnownModules, integrityModuleRow{
					Name: m.Name, Role: m.Role, Commit: m.Commit, SHA256: m.SHA256,
				})
			}
			for _, sess := range srv.lobby.Sessions() {
				if !sess.LoggedIn() {
					continue
				}
				reply.ConnectedSessions++
				snap := sess.IntegritySnapshot()
				if snap.Consented {
					reply.ConsentedSessions++
				}
				reply.ActiveDetections += snap.Detections
			}
		}
		return reply, nil
	})

	a.HandleAudited("integrity.sessions", func(args map[string]string) (any, error) {
		filter := strings.TrimSpace(args["account"])
		mode := srv.cfg.IntegrityMode
		if mode == "" {
			mode = lobby.IntegrityOff
		}
		rows := []lobby.IntegritySnapshot{}
		if srv.lobby != nil {
			for _, sess := range srv.lobby.Sessions() {
				if !sess.LoggedIn() {
					continue
				}
				snap := sess.IntegritySnapshot()
				if filter != "" && !strings.EqualFold(snap.Account, filter) {
					continue
				}
				rows = append(rows, snap)
			}
		}
		slices.SortFunc(rows, func(x, y lobby.IntegritySnapshot) int {
			if c := strings.Compare(x.Account, y.Account); c != 0 {
				return c
			}
			return x.ConnID - y.ConnID
		})
		return integritySessionsReply{Mode: mode, Sessions: rows}, nil
	}, "account")

	a.HandleAudited("integrity.detections", func(args map[string]string) (any, error) {
		limit, err := limitArg(args["limit"])
		if err != nil {
			return nil, err
		}
		account := strings.TrimSpace(args["account"])
		rows, err := readIntegrityDetections(srv.integrityDir, account, limit)
		if err != nil {
			return nil, err
		}
		return integrityDetectionsReply{Detections: rows}, nil
	}, "limit", "account")

	a.HandleAudited("aimstats.recent", func(args map[string]string) (any, error) {
		limit := 20
		if text := strings.TrimSpace(args["limit"]); text != "" {
			n, err := strconv.Atoi(text)
			if err != nil || n < 1 || n > 200 {
				return nil, fmt.Errorf("limit is %q, not a number from 1 to 200", text)
			}
			limit = n
		}
		reviewOnly := false
		if text := strings.TrimSpace(args["review_only"]); text != "" {
			v, err := strconv.ParseBool(text)
			if err != nil {
				return nil, fmt.Errorf("review_only is %q, not true or false", text)
			}
			reviewOnly = v
		}
		player := strings.TrimSpace(args["player"])
		var dirs []string
		if srv.logFile != "" {
			dirs = append(dirs, filepath.Dir(srv.logFile))
		}
		if srv.deps != nil && srv.deps.InputsDir != "" && !slices.Contains(dirs, srv.deps.InputsDir) {
			dirs = append(dirs, srv.deps.InputsDir)
		}
		rows, err := readRecentAimStats(dirs, player, reviewOnly, limit)
		if err != nil {
			return nil, err
		}
		return aimStatsRecentReply{Matches: rows}, nil
	}, "limit", "review_only", "player")
}

func readIntegrityDetections(dir, account string, limit int) ([]integrityDetectionRow, error) {
	rows := []integrityDetectionRow{}
	if dir == "" {
		return rows, nil
	}
	matches, err := filepath.Glob(filepath.Join(dir, "integrity-????-??-??.jsonl"))
	if err != nil {
		return nil, err
	}
	slices.Sort(matches)
	slices.Reverse(matches) // newest day first

	for _, path := range matches {
		if len(rows) >= limit {
			break
		}
		fileRows, err := readDetectionsFromFile(path, account, limit-len(rows))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, err
		}
		rows = append(rows, fileRows...)
	}
	return rows, nil
}

func readDetectionsFromFile(path, account string, remaining int) ([]integrityDetectionRow, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	base := filepath.Base(path)
	var found []integrityDetectionRow
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec struct {
			Time    string          `json:"time"`
			Account string          `json:"account"`
			Name    string          `json:"name"`
			ID      uint32          `json:"id"`
			Value   json.RawMessage `json:"value"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		if account != "" && !strings.EqualFold(rec.Account, account) {
			continue
		}
		if !isStoredIntegrityDetection(rec.ID, rec.Name, rec.Value) {
			continue
		}
		found = append(found, integrityDetectionRow{
			File:    base,
			Time:    rec.Time,
			Account: rec.Account,
			Name:    rec.Name,
			ID:      rec.ID,
			Value:   rec.Value,
		})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	slices.Reverse(found) // newest lines first
	if len(found) > remaining {
		found = found[:remaining]
	}
	return found, nil
}

func isStoredIntegrityDetection(id uint32, name string, rawValue json.RawMessage) bool {
	if name == "integrityTimeout" || name == "integrityStrictDLL" {
		return true
	}
	var val map[string]any
	parsed := json.Unmarshal(rawValue, &val) == nil
	if id == 38202 {
		if parsed {
			if b, ok := val["selfTest"].(bool); ok && b {
				return false
			}
			if check, ok1 := val["check"].(float64); ok1 && int(check) == 115 {
				if code, ok2 := val["code"].(float64); ok2 && (int(code) == 0 || int(code) == 2) {
					return false
				}
			}
		}
		return true
	}
	if !parsed {
		return false
	}
	if b, ok := val["detection"].(bool); ok && b {
		return true
	}
	if b, ok := val["impersonation"].(bool); ok && b {
		return true
	}
	if mod, ok := val["module"].(map[string]any); ok {
		if b, ok := mod["impersonation"].(bool); ok && b {
			return true
		}
	}
	switch val["kind"] {
	case "file", "window":
		return true
	case "handles":
		if list, ok := val["detections"].([]any); ok && len(list) > 0 {
			return true
		}
	}
	return false
}

func readRecentAimStats(dirs []string, player string, reviewOnly bool, limit int) ([]aimStatsMatchRow, error) {
	type fileEntry struct {
		path    string
		modTime time.Time
	}
	seen := map[string]bool{}
	var files []fileEntry
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		for _, pattern := range []string{"*-aimstats.json", "*-aimstats-*.json"} {
			matches, err := filepath.Glob(filepath.Join(dir, pattern))
			if err != nil {
				return nil, err
			}
			for _, m := range matches {
				if seen[m] {
					continue
				}
				seen[m] = true
				info, err := os.Stat(m)
				if err != nil || !info.Mode().IsRegular() {
					continue
				}
				files = append(files, fileEntry{path: m, modTime: info.ModTime()})
			}
		}
	}
	slices.SortFunc(files, func(a, b fileEntry) int {
		if !a.modTime.Equal(b.modTime) {
			if a.modTime.After(b.modTime) {
				return -1
			}
			return 1
		}
		return strings.Compare(b.path, a.path)
	})

	rows := []aimStatsMatchRow{}
	for _, fe := range files {
		if len(rows) >= limit {
			break
		}
		raw, err := os.ReadFile(fe.path)
		if err != nil {
			continue
		}
		var doc struct {
			Match   string            `json:"match"`
			Players []aimstat.Summary `json:"players"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			continue
		}
		var filtered []aimstat.Summary
		anyReview := false
		for _, p := range doc.Players {
			if player != "" && !strings.EqualFold(p.Player, player) {
				continue
			}
			if reviewOnly && !p.Review {
				continue
			}
			if p.Review {
				anyReview = true
			}
			filtered = append(filtered, p)
		}
		if len(filtered) == 0 && (player != "" || reviewOnly) {
			continue
		}
		rows = append(rows, aimStatsMatchRow{
			File:    filepath.Base(fe.path),
			Time:    fe.modTime.UTC().Format(time.RFC3339),
			Match:   doc.Match,
			Review:  anyReview,
			Players: filtered,
		})
	}
	return rows, nil
}
