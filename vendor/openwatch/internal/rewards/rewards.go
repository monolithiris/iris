// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package rewards implements non-commercial server economy configuration and
// operator-issued reward code redemptions.
//
// All rewards are strictly non-commercial: there is no fiat currency, no
// pricing, no checkout URLs, and no payment tokens. Operators configure server
// progression behavior (sandbox vs. progression loot-box replenishment and
// Happy Hour XP multipliers) and issue redeemable reward codes that grant
// in-game credits, competitive points, league tokens, loot boxes, or unlock
// items.
package rewards

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"openwatch/internal/fileutil"
)

// Economy modes.
const (
	// ModeSandbox is the default server economy mode: low loot-box stock is
	// automatically refilled when opening boxes.
	ModeSandbox = "sandbox"
	// ModeProgression disables automatic loot-box stock refills and lets
	// operators configure custom starter balances and boxes for new accounts.
	ModeProgression = "progression"
)

// Match XP multiplier bounds.
const (
	DefaultXPMultiplier = 1.0
	MinXPMultiplier     = 0.5
	MaxXPMultiplier     = 10.0
)

// Default per-account brute-force protection limits for code redemption.
const (
	DefaultMaxFailedAttempts = 5
	DefaultRateLimitWindow   = time.Minute
	maxBoxesPerGrant         = 1000
	maxBalanceGrant          = math.MaxInt32
)

// Sentinel errors returned by Store operations.
var (
	ErrCodeNotFound        = errors.New("reward code not found")
	ErrCodeExpired         = errors.New("reward code expired")
	ErrCodeRevoked         = errors.New("reward code revoked")
	ErrCodeLimitReached    = errors.New("reward code use limit reached")
	ErrAccountLimitReached = errors.New("reward code already redeemed by this account")
	ErrRateLimited         = errors.New("too many failed redemption attempts; please wait before trying again")
	ErrCodeExists          = errors.New("reward code already exists")
	ErrInvalidCode         = errors.New("invalid reward code format")
	ErrInvalidGrants       = errors.New("invalid reward grants")
)

var codePattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{2,63}$`)

// EconomyConfig controls non-commercial server progression behavior.
type EconomyConfig struct {
	// Mode is "sandbox" (default) or "progression". In "progression", opening a
	// loot box does not automatically refill low box stock.
	Mode string `json:"mode"`
	// XPMultiplier scales earned match XP (default 1.0, clamped to [0.5, 10.0]).
	// Values strictly greater than 1.0 enable the native Happy Hour XP notice.
	XPMultiplier float64 `json:"xp_multiplier"`

	// Optional starter grants applied to newly created accounts in progression mode.
	StarterCredits      int            `json:"starter_credits,omitempty"`
	StarterCompPoints   int            `json:"starter_comp_points,omitempty"`
	StarterLeagueTokens int            `json:"starter_league_tokens,omitempty"`
	StarterBoxes        map[uint32]int `json:"starter_boxes,omitempty"`
}

// DefaultEconomyConfig returns the default sandbox economy configuration.
func DefaultEconomyConfig() EconomyConfig {
	return EconomyConfig{
		Mode:         ModeSandbox,
		XPMultiplier: DefaultXPMultiplier,
	}
}

// NormalizeMode validates and normalizes an economy mode name.
// An empty string defaults to ModeSandbox.
func NormalizeMode(mode string) (string, error) {
	m := strings.ToLower(strings.TrimSpace(mode))
	switch m {
	case "", ModeSandbox:
		return ModeSandbox, nil
	case ModeProgression:
		return ModeProgression, nil
	default:
		return "", fmt.Errorf("unknown economy mode %q: use %q or %q", mode, ModeSandbox, ModeProgression)
	}
}

// ClampXPMultiplier clamps mult into [MinXPMultiplier, MaxXPMultiplier].
// Zero or NaN defaults to DefaultXPMultiplier (1.0).
func ClampXPMultiplier(mult float64) float64 {
	if mult == 0 || math.IsNaN(mult) {
		return DefaultXPMultiplier
	}
	if math.IsInf(mult, -1) || mult < MinXPMultiplier {
		return MinXPMultiplier
	}
	if math.IsInf(mult, 1) || mult > MaxXPMultiplier {
		return MaxXPMultiplier
	}
	return mult
}

// ValidateXPMultiplier checks that mult is a finite value within [MinXPMultiplier, MaxXPMultiplier].
func ValidateXPMultiplier(mult float64) error {
	if math.IsNaN(mult) || math.IsInf(mult, 0) || mult < MinXPMultiplier || mult > MaxXPMultiplier {
		return fmt.Errorf("xp_multiplier must be between %.1f and %.1f", MinXPMultiplier, MaxXPMultiplier)
	}
	return nil
}

// Normalized returns a copy of c with defaults applied and XPMultiplier clamped.
func (c EconomyConfig) Normalized() EconomyConfig {
	out := c
	mode, err := NormalizeMode(c.Mode)
	if err != nil {
		mode = ModeSandbox
	}
	out.Mode = mode
	out.XPMultiplier = ClampXPMultiplier(c.XPMultiplier)
	if len(c.StarterBoxes) > 0 {
		out.StarterBoxes = maps.Clone(c.StarterBoxes)
	}
	return out
}

// AutoRefill reports whether opening a loot box should auto-refill low stock.
func (c EconomyConfig) AutoRefill() bool {
	return strings.ToLower(strings.TrimSpace(c.Mode)) != ModeProgression
}

// HappyHour reports whether the configured XP multiplier activates Happy Hour bonus XP.
func (c EconomyConfig) HappyHour() bool {
	return ClampXPMultiplier(c.XPMultiplier) > DefaultXPMultiplier
}

// HasStarterOverrides reports whether any starter balance or box override is configured.
func (c EconomyConfig) HasStarterOverrides() bool {
	if c.StarterCredits > 0 || c.StarterCompPoints > 0 || c.StarterLeagueTokens > 0 {
		return true
	}
	for _, n := range c.StarterBoxes {
		if n > 0 {
			return true
		}
	}
	return false
}

// Grants describes the in-game rewards granted when a RewardCode is redeemed.
type Grants struct {
	Credits      int            `json:"credits,omitempty"`
	CompPoints   int            `json:"comp_points,omitempty"`
	LeagueTokens int            `json:"league_tokens,omitempty"`
	Boxes        map[uint32]int `json:"boxes,omitempty"`
	Items        []uint64       `json:"items,omitempty"`
}

// Empty reports whether g grants nothing.
func (g Grants) Empty() bool {
	if g.Credits > 0 || g.CompPoints > 0 || g.LeagueTokens > 0 || len(g.Items) > 0 {
		return false
	}
	for _, n := range g.Boxes {
		if n > 0 {
			return false
		}
	}
	return true
}

// Clone returns a deep copy of g.
func (g Grants) Clone() Grants {
	out := g
	if len(g.Boxes) > 0 {
		out.Boxes = maps.Clone(g.Boxes)
	} else {
		out.Boxes = nil
	}
	if len(g.Items) > 0 {
		out.Items = slices.Clone(g.Items)
	} else {
		out.Items = nil
	}
	return out
}

// Validate checks that g has valid, non-negative, non-empty grants.
func (g Grants) Validate() error {
	if g.Credits < 0 || g.Credits > maxBalanceGrant {
		return fmt.Errorf("%w: credits must be between 0 and %d", ErrInvalidGrants, maxBalanceGrant)
	}
	if g.CompPoints < 0 || g.CompPoints > maxBalanceGrant {
		return fmt.Errorf("%w: comp_points must be between 0 and %d", ErrInvalidGrants, maxBalanceGrant)
	}
	if g.LeagueTokens < 0 || g.LeagueTokens > maxBalanceGrant {
		return fmt.Errorf("%w: league_tokens must be between 0 and %d", ErrInvalidGrants, maxBalanceGrant)
	}
	totalBoxes := 0
	for boxType, count := range g.Boxes {
		if count <= 0 || count > maxBoxesPerGrant {
			return fmt.Errorf("%w: box type %d count %d must be between 1 and %d", ErrInvalidGrants, boxType, count, maxBoxesPerGrant)
		}
		totalBoxes += count
		if totalBoxes > maxBoxesPerGrant {
			return fmt.Errorf("%w: total boxes per grant cannot exceed %d", ErrInvalidGrants, maxBoxesPerGrant)
		}
	}
	for _, item := range g.Items {
		if item == 0 {
			return fmt.Errorf("%w: item GUID cannot be 0", ErrInvalidGrants)
		}
	}
	if g.Empty() {
		return fmt.Errorf("%w: at least one currency, box, or item grant is required", ErrInvalidGrants)
	}
	return nil
}

// Summary formats a concise player-facing description of g.
// boxName optionally maps a box type ID to its display name; when nil or
// returning empty, the numeric box type is used.
func (g Grants) Summary(boxName func(uint32) string) string {
	var parts []string
	if g.Credits > 0 {
		parts = append(parts, fmt.Sprintf("+%d credits", g.Credits))
	}
	if g.CompPoints > 0 {
		parts = append(parts, fmt.Sprintf("+%d competitive points", g.CompPoints))
	}
	if g.LeagueTokens > 0 {
		parts = append(parts, fmt.Sprintf("+%d league tokens", g.LeagueTokens))
	}
	if len(g.Boxes) > 0 {
		types := make([]uint32, 0, len(g.Boxes))
		for t := range g.Boxes {
			types = append(types, t)
		}
		slices.Sort(types)
		for _, t := range types {
			n := g.Boxes[t]
			if n <= 0 {
				continue
			}
			label := ""
			if boxName != nil {
				label = boxName(t)
			}
			if label == "" {
				label = fmt.Sprintf("type-%d", t)
			}
			noun := "boxes"
			if n == 1 {
				noun = "box"
			}
			parts = append(parts, fmt.Sprintf("+%d %s %s", n, label, noun))
		}
	}
	if len(g.Items) == 1 {
		parts = append(parts, "+1 item")
	} else if len(g.Items) > 1 {
		parts = append(parts, fmt.Sprintf("+%d items", len(g.Items)))
	}
	return strings.Join(parts, ", ")
}

// RewardCode is one operator-issued redeemable code and its usage state.
type RewardCode struct {
	Code            string         `json:"code"`
	Label           string         `json:"label,omitempty"`
	MaxUses         int            `json:"max_uses"`              // 0 = unlimited
	PerAccountLimit int            `json:"per_account_limit"`     // default 1
	ExpiresAt       *time.Time     `json:"expires_at,omitempty"`  // optional UTC expiry
	Revoked         bool           `json:"revoked,omitempty"`     // true once revoked
	Grants          Grants         `json:"grants"`                // in-game grants
	RedeemedBy      map[string]int `json:"redeemed_by,omitempty"` // lowercased account name -> redemptions
	CreatedAt       time.Time      `json:"created_at,omitempty"`  // UTC creation time
}

// TotalUses returns the total number of redemptions across all accounts.
func (c RewardCode) TotalUses() int {
	total := 0
	for _, n := range c.RedeemedBy {
		total += n
	}
	return total
}

// Clone returns a deep copy of c.
func (c RewardCode) Clone() RewardCode {
	out := c
	if c.ExpiresAt != nil {
		t := c.ExpiresAt.UTC()
		out.ExpiresAt = &t
	}
	out.Grants = c.Grants.Clone()
	if len(c.RedeemedBy) > 0 {
		out.RedeemedBy = maps.Clone(c.RedeemedBy)
	} else {
		out.RedeemedBy = map[string]int{}
	}
	return out
}

// NormalizeCode canonicalizes a reward code to trimmed uppercase.
func NormalizeCode(raw string) string {
	return strings.ToUpper(strings.TrimSpace(raw))
}

// ValidCode reports whether code (after NormalizeCode) is a valid reward code.
func ValidCode(code string) bool {
	return codePattern.MatchString(NormalizeCode(code))
}

type storeFile struct {
	Codes []RewardCode `json:"codes"`
}

// Store persists and redeems reward codes with atomic JSON writes (mode 0600)
// and per-account brute-force rate limiting.
type Store struct {
	path            string
	maxFailed       int
	rateLimitWindow time.Duration
	mu              sync.Mutex
	codes           map[string]*RewardCode
	failedByAccount map[string][]time.Time
}

// Open loads a reward code store from path. A missing file starts an empty store
// without error; the file is written atomically (mode 0600) on the first mutation.
// An empty path creates an in-memory-only store (useful for tests).
func Open(path string) (*Store, error) {
	s := &Store{
		path:            path,
		maxFailed:       DefaultMaxFailedAttempts,
		rateLimitWindow: DefaultRateLimitWindow,
		codes:           map[string]*RewardCode{},
		failedByAccount: map[string][]time.Time{},
	}
	if path == "" {
		return s, nil
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) || len(bytes.TrimSpace(raw)) == 0 {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("rewards: read %s: %w", path, err)
	}
	var sf storeFile
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sf); err != nil {
		return nil, fmt.Errorf("rewards: decode %s: %w", path, err)
	}
	for _, rc := range sf.Codes {
		norm := NormalizeCode(rc.Code)
		if norm == "" {
			continue
		}
		cp := rc.Clone()
		cp.Code = norm
		if cp.PerAccountLimit <= 0 {
			cp.PerAccountLimit = 1
		}
		if cp.RedeemedBy == nil {
			cp.RedeemedBy = map[string]int{}
		}
		s.codes[norm] = &cp
	}
	return s, nil
}

// SetRateLimit configures the per-account failed-attempt limit and window.
// Non-positive values keep the defaults.
func (s *Store) SetRateLimit(maxFailed int, window time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if maxFailed > 0 {
		s.maxFailed = maxFailed
	}
	if window > 0 {
		s.rateLimitWindow = window
	}
}

// Create validates, stores, and atomically persists a new reward code.
func (s *Store) Create(rc RewardCode) (RewardCode, error) {
	norm := NormalizeCode(rc.Code)
	if !codePattern.MatchString(norm) {
		return RewardCode{}, fmt.Errorf("%w: code must be 3-64 uppercase letters, digits, or hyphens starting with a letter or digit", ErrInvalidCode)
	}
	if rc.MaxUses < 0 {
		return RewardCode{}, errors.New("max_uses must be 0 (unlimited) or greater")
	}
	if err := rc.Grants.Validate(); err != nil {
		return RewardCode{}, err
	}
	entry := rc.Clone()
	entry.Code = norm
	entry.Label = strings.TrimSpace(entry.Label)
	if entry.PerAccountLimit <= 0 {
		entry.PerAccountLimit = 1
	}
	entry.RedeemedBy = map[string]int{}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.codes[norm]; exists {
		return RewardCode{}, ErrCodeExists
	}
	s.codes[norm] = &entry
	if err := s.saveLocked(); err != nil {
		delete(s.codes, norm)
		return RewardCode{}, err
	}
	return entry.Clone(), nil
}

// List returns deep copies of all reward codes sorted by code.
func (s *Store) List() []RewardCode {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]RewardCode, 0, len(s.codes))
	for _, rc := range s.codes {
		out = append(out, rc.Clone())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// Get looks up one reward code by name (case-insensitively).
func (s *Store) Get(code string) (RewardCode, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rc, ok := s.codes[NormalizeCode(code)]
	if !ok {
		return RewardCode{}, false
	}
	return rc.Clone(), true
}

// Revoke marks an existing reward code as revoked and persists the change.
func (s *Store) Revoke(code string) (RewardCode, error) {
	norm := NormalizeCode(code)
	s.mu.Lock()
	defer s.mu.Unlock()
	rc, ok := s.codes[norm]
	if !ok {
		return RewardCode{}, ErrCodeNotFound
	}
	was := rc.Revoked
	rc.Revoked = true
	if err := s.saveLocked(); err != nil {
		rc.Revoked = was
		return RewardCode{}, err
	}
	return rc.Clone(), nil
}

// Redeem attempts to redeem code for account at time now.
// Failed attempts are counted per lowercased account name; once the rate limit
// is exceeded within the sliding window, ErrRateLimited is returned immediately.
func (s *Store) Redeem(account, code string, now time.Time) (Grants, error) {
	acct := strings.ToLower(strings.TrimSpace(account))
	if acct == "" {
		return Grants{}, errors.New("account name is required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.isRateLimitedLocked(acct, now) {
		return Grants{}, ErrRateLimited
	}

	norm := NormalizeCode(code)
	if !codePattern.MatchString(norm) {
		s.recordFailureLocked(acct, now)
		return Grants{}, ErrCodeNotFound
	}

	rc, ok := s.codes[norm]
	if !ok {
		s.recordFailureLocked(acct, now)
		return Grants{}, ErrCodeNotFound
	}
	if rc.Revoked {
		s.recordFailureLocked(acct, now)
		return Grants{}, ErrCodeRevoked
	}
	if rc.ExpiresAt != nil && !now.Before(*rc.ExpiresAt) {
		s.recordFailureLocked(acct, now)
		return Grants{}, ErrCodeExpired
	}
	if rc.MaxUses > 0 && rc.TotalUses() >= rc.MaxUses {
		s.recordFailureLocked(acct, now)
		return Grants{}, ErrCodeLimitReached
	}
	perAccount := rc.PerAccountLimit
	if perAccount <= 0 {
		perAccount = 1
	}
	if rc.RedeemedBy[acct] >= perAccount {
		s.recordFailureLocked(acct, now)
		return Grants{}, ErrAccountLimitReached
	}

	if rc.RedeemedBy == nil {
		rc.RedeemedBy = map[string]int{}
	}
	rc.RedeemedBy[acct]++
	if err := s.saveLocked(); err != nil {
		rc.RedeemedBy[acct]--
		if rc.RedeemedBy[acct] <= 0 {
			delete(rc.RedeemedBy, acct)
		}
		return Grants{}, err
	}
	return rc.Grants.Clone(), nil
}

// RollbackRedeem reverses one recorded redemption for account and code (for example
// if persisting the player's profile failed after Redeem succeeded).
func (s *Store) RollbackRedeem(account, code string) error {
	acct := strings.ToLower(strings.TrimSpace(account))
	norm := NormalizeCode(code)
	s.mu.Lock()
	defer s.mu.Unlock()
	rc, ok := s.codes[norm]
	if !ok {
		return nil
	}
	if rc.RedeemedBy[acct] <= 0 {
		return nil
	}
	rc.RedeemedBy[acct]--
	if rc.RedeemedBy[acct] == 0 {
		delete(rc.RedeemedBy, acct)
	}
	return s.saveLocked()
}

func (s *Store) isRateLimitedLocked(acct string, now time.Time) bool {
	fails := s.pruneFailuresLocked(acct, now)
	return len(fails) >= s.maxFailed
}

func (s *Store) recordFailureLocked(acct string, now time.Time) {
	fails := s.pruneFailuresLocked(acct, now)
	s.failedByAccount[acct] = append(fails, now)
}

func (s *Store) pruneFailuresLocked(acct string, now time.Time) []time.Time {
	fails := s.failedByAccount[acct]
	if len(fails) == 0 {
		return nil
	}
	cutoff := now.Add(-s.rateLimitWindow)
	kept := fails[:0]
	for _, ts := range fails {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(s.failedByAccount, acct)
		return nil
	}
	s.failedByAccount[acct] = kept
	return kept
}

func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("rewards: mkdir: %w", err)
	}
	list := make([]RewardCode, 0, len(s.codes))
	for _, rc := range s.codes {
		list = append(list, rc.Clone())
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Code < list[j].Code })
	raw, err := json.MarshalIndent(storeFile{Codes: list}, "", "  ")
	if err != nil {
		return fmt.Errorf("rewards: encode: %w", err)
	}
	return fileutil.WriteAtomic(s.path, append(raw, '\n'), 0o600)
}
