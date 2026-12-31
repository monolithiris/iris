// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
	"openwatch/internal/catalog"
	"openwatch/internal/guid"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/rewards"
)

// rewardCodesFile is the JSON file inside local/ storing operator-issued reward codes.
const rewardCodesFile = "reward_codes.json"

type rewardsState struct {
	mu        sync.RWMutex
	store     *rewards.Store
	economy   rewards.EconomyConfig
	clearHook func()
}

var (
	serverRewardsMu sync.Mutex
	serverRewards   = map[*Server]*rewardsState{}
)

func (srv *Server) rewardsState() *rewardsState {
	serverRewardsMu.Lock()
	defer serverRewardsMu.Unlock()
	st, ok := serverRewards[srv]
	if !ok {
		mem, _ := rewards.Open("")
		st = &rewardsState{
			store:   mem,
			economy: rewards.DefaultEconomyConfig(),
		}
		serverRewards[srv] = st
	}
	return st
}

// initRewards loads local/reward_codes.json (when localDir is non-empty), applies
// the configured economy mode and XP multiplier, and wires lobby handlers for
// loot-box auto-refill and the player .redeem chat command.
func (srv *Server) initRewards(localDir, mode string, xpMult float64) error {
	normMode, err := rewards.NormalizeMode(mode)
	if err != nil {
		return fmt.Errorf("economy mode: %w", err)
	}
	if xpMult != 0 {
		if err := rewards.ValidateXPMultiplier(xpMult); err != nil {
			return err
		}
	}
	econ := rewards.EconomyConfig{
		Mode:         normMode,
		XPMultiplier: rewards.ClampXPMultiplier(xpMult),
	}

	path := ""
	if localDir != "" {
		path = filepath.Join(localDir, rewardCodesFile)
	}
	store, err := rewards.Open(path)
	if err != nil {
		return fmt.Errorf("reward codes: %w", err)
	}

	st := srv.rewardsState()
	st.mu.Lock()
	if st.clearHook != nil {
		st.clearHook()
		st.clearHook = nil
	}
	st.store = store
	st.economy = econ
	if srv.lobby != nil {
		if srv.lobby.Content != nil {
			srv.lobby.Content.SetXPMultiplier(econ.XPMultiplier)
		}
		st.clearHook = handlers.SetRewardsHooks(srv.lobby, handlers.RewardsHooks{
			AutoRefill: func() bool {
				return srv.economyConfig().AutoRefill()
			},
			RedeemCode: func(account, code string) (rewards.Grants, error) {
				return st.getStore().Redeem(account, code, time.Now().UTC())
			},
			RollbackRedeem: func(account, code string) {
				_ = st.getStore().RollbackRedeem(account, code)
			},
		})
	}
	st.mu.Unlock()
	return nil
}

// closeRewards removes lobby handler hooks and releases per-server rewards state.
func (srv *Server) closeRewards() {
	serverRewardsMu.Lock()
	st := serverRewards[srv]
	delete(serverRewards, srv)
	serverRewardsMu.Unlock()
	if st == nil {
		return
	}
	st.mu.Lock()
	if st.clearHook != nil {
		st.clearHook()
		st.clearHook = nil
	}
	st.mu.Unlock()
}

func (st *rewardsState) getStore() *rewards.Store {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.store
}

func (srv *Server) economyConfig() rewards.EconomyConfig {
	st := srv.rewardsState()
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.economy.Normalized()
}

// redeemCodeForAccount redeems code for account outside the lobby state lock,
// applying grants via changeProfile (which persists and pushes live profile
// updates via lobby.PushProfile) and notifying the player if connected.
func (srv *Server) redeemCodeForAccount(account, code string) (string, error) {
	store := srv.rewardsState().getStore()
	grants, err := store.Redeem(account, code, time.Now().UTC())
	if err != nil {
		return "", err
	}
	online, err := srv.changeProfile(account, func(p *accounts.Profile) ([]uint64, error) {
		var coll = srv.lobby.Content.Collection
		return handlers.ApplyRewardGrants(coll, p, grants), nil
	})
	if err != nil {
		_ = store.RollbackRedeem(account, code)
		return "", err
	}
	summary := grants.Summary(rewardBoxName)
	msg := "Reward code redeemed"
	if summary != "" {
		msg += ": " + summary
	}
	msg += "."
	if online {
		srv.lobby.LockState()
		id := accounts.ID(account)
		srv.lobby.Notice(id, msg)
		srv.lobby.Tell(id, msg)
		srv.lobby.UnlockState()
	}
	return msg, nil
}

func rewardBoxName(boxType uint32) string {
	if kind, ok := catalog.BoxTypeByID(int(boxType)); ok {
		return kind.Name
	}
	return ""
}

// rewardCodeRow is one reward code as returned by reward.code.list / create / revoke.
type rewardCodeRow struct {
	Code            string           `json:"code"`
	Label           string           `json:"label,omitempty"`
	Status          string           `json:"status"` // active, revoked, expired, exhausted
	MaxUses         int              `json:"max_uses"`
	Uses            int              `json:"uses"`
	Remaining       *int             `json:"remaining,omitempty"`
	PerAccountLimit int              `json:"per_account_limit"`
	ExpiresAt       string           `json:"expires_at,omitempty"`
	Revoked         bool             `json:"revoked"`
	Grants          rewardGrantsView `json:"grants"`
}

type rewardGrantsView struct {
	Credits      int            `json:"credits,omitempty"`
	CompPoints   int            `json:"comp_points,omitempty"`
	LeagueTokens int            `json:"league_tokens,omitempty"`
	Boxes        map[string]int `json:"boxes,omitempty"`
	Items        []string       `json:"items,omitempty"`
}

func toRewardCodeRow(rc rewards.RewardCode, now time.Time) rewardCodeRow {
	uses := rc.TotalUses()
	status := "active"
	switch {
	case rc.Revoked:
		status = "revoked"
	case rc.ExpiresAt != nil && !now.Before(*rc.ExpiresAt):
		status = "expired"
	case rc.MaxUses > 0 && uses >= rc.MaxUses:
		status = "exhausted"
	}
	row := rewardCodeRow{
		Code:            rc.Code,
		Label:           rc.Label,
		Status:          status,
		MaxUses:         rc.MaxUses,
		Uses:            uses,
		PerAccountLimit: rc.PerAccountLimit,
		Revoked:         rc.Revoked,
		Grants: rewardGrantsView{
			Credits:      rc.Grants.Credits,
			CompPoints:   rc.Grants.CompPoints,
			LeagueTokens: rc.Grants.LeagueTokens,
		},
	}
	if rc.MaxUses > 0 {
		rem := max(rc.MaxUses-uses, 0)
		row.Remaining = &rem
	}
	if rc.ExpiresAt != nil {
		row.ExpiresAt = rc.ExpiresAt.UTC().Format(time.RFC3339)
	}
	if len(rc.Grants.Boxes) > 0 {
		row.Grants.Boxes = make(map[string]int, len(rc.Grants.Boxes))
		for t, n := range rc.Grants.Boxes {
			key := rewardBoxName(t)
			if key == "" {
				key = strconv.FormatUint(uint64(t), 10)
			}
			row.Grants.Boxes[key] = n
		}
	}
	if len(rc.Grants.Items) > 0 {
		row.Grants.Items = make([]string, len(rc.Grants.Items))
		for i, g := range rc.Grants.Items {
			row.Grants.Items[i] = guid.Format(g)
		}
	}
	return row
}

type economyStatusReply struct {
	Mode         string  `json:"mode"`
	AutoRefill   bool    `json:"auto_refill"`
	XPMultiplier float64 `json:"xp_multiplier"`
	HappyHour    bool    `json:"happy_hour"`
	CodesTotal   int     `json:"codes_total"`
	CodesActive  int     `json:"codes_active"`
}

// registerRewardActs registers the non-commercial reward code and economy admin acts.
func (srv *Server) registerRewardActs(a *admin.Server) {
	a.HandleAudited("reward.code.create", func(args map[string]string) (any, error) {
		return srv.rewardCodeCreateAct(args)
	}, "code", "label", "max_uses", "per_account_limit", "expires_at", "expires_in",
		"credits", "comp_points", "league_tokens", "boxes", "box_type", "items")

	a.Handle("reward.code.list", func(map[string]string) (any, error) {
		now := time.Now().UTC()
		codes := srv.rewardsState().getStore().List()
		rows := make([]rewardCodeRow, len(codes))
		for i, rc := range codes {
			rows[i] = toRewardCodeRow(rc, now)
		}
		return map[string]any{"codes": rows}, nil
	})

	a.HandleAudited("reward.code.revoke", func(args map[string]string) (any, error) {
		code := strings.TrimSpace(args["code"])
		if code == "" {
			return nil, errors.New("code is required")
		}
		rc, err := srv.rewardsState().getStore().Revoke(code)
		if err != nil {
			return nil, err
		}
		return toRewardCodeRow(rc, time.Now().UTC()), nil
	}, "code")

	a.Handle("economy.status", func(map[string]string) (any, error) {
		return srv.economyStatusReply(), nil
	})

	a.HandleAudited("economy.set", func(args map[string]string) (any, error) {
		return srv.economySetAct(args)
	}, "mode", "xp_multiplier")
}

func (srv *Server) economyStatusReply() economyStatusReply {
	econ := srv.economyConfig()
	now := time.Now().UTC()
	codes := srv.rewardsState().getStore().List()
	active := 0
	for _, rc := range codes {
		if toRewardCodeRow(rc, now).Status == "active" {
			active++
		}
	}
	return economyStatusReply{
		Mode:         econ.Mode,
		AutoRefill:   econ.AutoRefill(),
		XPMultiplier: econ.XPMultiplier,
		HappyHour:    econ.HappyHour(),
		CodesTotal:   len(codes),
		CodesActive:  active,
	}
}

func (srv *Server) economySetAct(args map[string]string) (any, error) {
	modeArg := strings.TrimSpace(args["mode"])
	multArg := strings.TrimSpace(args["xp_multiplier"])
	if modeArg == "" && multArg == "" {
		return nil, errors.New("nothing to change: give mode (sandbox or progression) or xp_multiplier (0.5 to 10.0)")
	}
	st := srv.rewardsState()
	st.mu.Lock()
	next := st.economy.Normalized()
	if modeArg != "" {
		norm, err := rewards.NormalizeMode(modeArg)
		if err != nil {
			st.mu.Unlock()
			return nil, err
		}
		next.Mode = norm
	}
	if multArg != "" {
		mult, err := strconv.ParseFloat(multArg, 64)
		if err != nil {
			st.mu.Unlock()
			return nil, fmt.Errorf("xp_multiplier %q is not a number", multArg)
		}
		if err := rewards.ValidateXPMultiplier(mult); err != nil {
			st.mu.Unlock()
			return nil, err
		}
		next.XPMultiplier = mult
	}
	st.economy = next
	if srv.lobby != nil && srv.lobby.Content != nil {
		srv.lobby.Content.SetXPMultiplier(next.XPMultiplier)
	}
	st.mu.Unlock()
	return srv.economyStatusReply(), nil
}

func (srv *Server) rewardCodeCreateAct(args map[string]string) (any, error) {
	code := strings.TrimSpace(args["code"])
	if code == "" {
		return nil, errors.New("code is required")
	}
	rc := rewards.RewardCode{
		Code:  code,
		Label: strings.TrimSpace(args["label"]),
	}
	if raw := strings.TrimSpace(args["max_uses"]); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("max_uses %q must be 0 (unlimited) or a positive integer", raw)
		}
		rc.MaxUses = n
	}
	if raw := strings.TrimSpace(args["per_account_limit"]); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return nil, fmt.Errorf("per_account_limit %q must be a positive integer", raw)
		}
		rc.PerAccountLimit = n
	}
	if expAt, expIn := strings.TrimSpace(args["expires_at"]), strings.TrimSpace(args["expires_in"]); expAt != "" && expIn != "" {
		return nil, errors.New("give either expires_at or expires_in, not both")
	} else if expAt != "" {
		t, err := time.Parse(time.RFC3339, expAt)
		if err != nil {
			return nil, fmt.Errorf("expires_at %q must be RFC3339 (e.g. 2026-12-31T23:59:59Z)", expAt)
		}
		utc := t.UTC()
		rc.ExpiresAt = &utc
	} else if expIn != "" {
		d, err := durationArg(expIn)
		if err != nil {
			return nil, fmt.Errorf("expires_in: %w", err)
		}
		utc := time.Now().UTC().Add(d)
		rc.ExpiresAt = &utc
	}

	parseGrantInt := func(key string) (int, error) {
		raw := strings.TrimSpace(args[key])
		if raw == "" {
			return 0, nil
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("%s %q must be a non-negative integer", key, raw)
		}
		return n, nil
	}
	var err error
	if rc.Grants.Credits, err = parseGrantInt("credits"); err != nil {
		return nil, err
	}
	if rc.Grants.CompPoints, err = parseGrantInt("comp_points"); err != nil {
		return nil, err
	}
	if rc.Grants.LeagueTokens, err = parseGrantInt("league_tokens"); err != nil {
		return nil, err
	}
	if raw := strings.TrimSpace(args["boxes"]); raw != "" {
		boxes, err := parseRewardBoxes(raw, args["box_type"])
		if err != nil {
			return nil, err
		}
		rc.Grants.Boxes = boxes
	}
	if raw := strings.TrimSpace(args["items"]); raw != "" {
		var items []uint64
		for _, tok := range strings.Split(raw, ",") {
			tok = strings.TrimSpace(tok)
			if tok == "" {
				continue
			}
			g, err := guid.ParseLoose(tok)
			if err != nil {
				return nil, fmt.Errorf("items has %q, which is not a GUID", tok)
			}
			if srv.lobby != nil && srv.lobby.Content != nil {
				if _, ok := srv.lobby.Content.Collection.Listed(g); !ok {
					return nil, fmt.Errorf("the item %s is not in the catalogue", guid.Format(g))
				}
			}
			if !slices.Contains(items, g) {
				items = append(items, g)
			}
		}
		rc.Grants.Items = items
	}

	created, err := srv.rewardsState().getStore().Create(rc)
	if err != nil {
		return nil, err
	}
	return toRewardCodeRow(created, time.Now().UTC()), nil
}

// parseRewardBoxes parses either a plain count ("5" with optional box_type) or a
// comma-separated list of "<box_type>:<count>" pairs (e.g. "Standard:3,4:2").
func parseRewardBoxes(raw, boxType string) (map[uint32]int, error) {
	out := map[uint32]int{}
	if !strings.Contains(raw, ":") && !strings.Contains(raw, ",") {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("boxes %q must be a positive integer or type:count pairs", raw)
		}
		bt, err := boxTypeArg(boxType)
		if err != nil {
			return nil, err
		}
		out[uint32(bt.ID)] = n
		return out, nil
	}
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		kindStr, countStr, ok := strings.Cut(entry, ":")
		if !ok {
			return nil, fmt.Errorf("boxes entry %q must use type:count format", entry)
		}
		bt, err := boxTypeArg(kindStr)
		if err != nil {
			return nil, err
		}
		n, err := strconv.Atoi(strings.TrimSpace(countStr))
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("boxes count %q must be a positive integer", countStr)
		}
		out[uint32(bt.ID)] += n
	}
	return out, nil
}

// rewardActDocs describes the five non-commercial reward code and economy admin acts.
var rewardActDocs = []admin.ActDoc{
	act("reward.code.create", "create a non-commercial reward code that players can redeem in lobby chat with .redeem <CODE>",
		req("code", "code string: 3-64 uppercase letters, digits, or hyphens"),
		opt("label", "optional operator note or display label"),
		opt("max_uses", "maximum total redemptions across all accounts (0 or omitted: unlimited)"),
		opt("per_account_limit", "maximum redemptions per account (default 1)"),
		opt("expires_at", "UTC expiration timestamp in RFC3339 format"),
		opt("expires_in", durationAbout+" until expiration"),
		opt("credits", "credits granted on redemption"),
		opt("comp_points", "competitive points granted on redemption"),
		opt("league_tokens", "league tokens granted on redemption"),
		opt("boxes", "loot boxes granted: a count N (with box_type) or comma-separated type:count pairs"),
		opt("box_type", "loot box type by name or number when boxes is a single count (default Standard)"),
		opt("items", "comma-separated catalog item GUIDs unlocked on redemption")),
	act("reward.code.list", "list all configured reward codes with their grants, redemption counts, and active status"),
	act("reward.code.revoke", "revoke an existing reward code so it can no longer be redeemed",
		req("code", "the reward code to revoke")),
	act("economy.status", "show the active non-commercial economy mode, loot-box auto-refill state, match XP multiplier, Happy Hour state, and reward code counts"),
	act("economy.set", "change the live non-commercial economy mode (sandbox or progression) and/or match XP multiplier (0.5 to 10.0; >1.0 enables Happy Hour)",
		opt("mode", "sandbox (auto-refill low box stock) or progression (no auto-refill)"),
		opt("xp_multiplier", "match XP multiplier from 0.5 to 10.0 (>1.0 enables Happy Hour XP notice)")),
}
