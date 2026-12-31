// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"reflect"
	"testing"
)

func TestAdminFormNewSubcommandsAndAddonCleanup(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		cmd      string
		operands []string
		wantAct  string
		wantArgs map[string]string
		wantOK   bool
	}{
		{
			name:     "integrity status",
			cmd:      "integrity",
			operands: []string{"status"},
			wantAct:  "integrity.status",
			wantArgs: map[string]string{},
			wantOK:   true,
		},
		{
			name:     "integrity sessions filtered",
			cmd:      "integrity",
			operands: []string{"sessions", "--account", "Alice"},
			wantAct:  "integrity.sessions",
			wantArgs: map[string]string{"account": "Alice"},
			wantOK:   true,
		},
		{
			name:     "integrity detections",
			cmd:      "integrity",
			operands: []string{"detections", "50", "--account=Bob"},
			wantAct:  "integrity.detections",
			wantArgs: map[string]string{"limit": "50", "account": "Bob"},
			wantOK:   true,
		},
		{
			name:     "aimstats with flags",
			cmd:      "aimstats",
			operands: []string{"--limit", "10", "--review-only=true", "--player", "Alice"},
			wantAct:  "aimstats.recent",
			wantArgs: map[string]string{"limit": "10", "review_only": "true", "player": "Alice"},
			wantOK:   true,
		},
		{
			name:     "economy status",
			cmd:      "economy",
			operands: []string{"status"},
			wantAct:  "economy.status",
			wantArgs: map[string]string{},
			wantOK:   true,
		},
		{
			name:     "economy set flags",
			cmd:      "economy",
			operands: []string{"set", "--mode", "progression", "--xp-multiplier", "2.0"},
			wantAct:  "economy.set",
			wantArgs: map[string]string{"mode": "progression", "xp_multiplier": "2.0"},
			wantOK:   true,
		},
		{
			name:     "economy set empty rejected",
			cmd:      "economy",
			operands: []string{"set"},
			wantOK:   false,
		},
		{
			name:     "reward-code create",
			cmd:      "reward-code",
			operands: []string{"create", "LAUNCH-2026", "--credits", "500", "--boxes", "3", "--max-uses=10"},
			wantAct:  "reward.code.create",
			wantArgs: map[string]string{"code": "LAUNCH-2026", "credits": "500", "boxes": "3", "max_uses": "10"},
			wantOK:   true,
		},
		{
			name:     "reward-code list",
			cmd:      "reward-code",
			operands: []string{"list"},
			wantAct:  "reward.code.list",
			wantArgs: map[string]string{},
			wantOK:   true,
		},
		{
			name:     "reward-code revoke",
			cmd:      "reward-code",
			operands: []string{"revoke", "LAUNCH-2026"},
			wantAct:  "reward.code.revoke",
			wantArgs: map[string]string{"code": "LAUNCH-2026"},
			wantOK:   true,
		},
		{
			name:     "server addon-on kept",
			cmd:      "addon-on",
			operands: []string{"panel"},
			wantAct:  "addon.on",
			wantArgs: map[string]string{"name": "panel"},
			wantOK:   true,
		},
		{
			name:     "server addon-off kept",
			cmd:      "addon-off",
			operands: []string{"panel"},
			wantAct:  "addon.off",
			wantArgs: map[string]string{"name": "panel"},
			wantOK:   true,
		},
		{
			name:     "removed addon-status rejected",
			cmd:      "addon-status",
			operands: []string{"foo"},
			wantOK:   false,
		},
		{
			name:     "removed addon-verify rejected",
			cmd:      "addon-verify",
			operands: nil,
			wantOK:   false,
		},
		{
			name:     "removed addon-restore rejected",
			cmd:      "addon-restore",
			operands: nil,
			wantOK:   false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			act, args, ok := adminForm(tc.cmd, tc.operands)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (act=%q args=%v)", ok, tc.wantOK, act, args)
			}
			if !ok {
				return
			}
			if act != tc.wantAct || !reflect.DeepEqual(args, tc.wantArgs) {
				t.Fatalf("got (%q, %v), want (%q, %v)", act, args, tc.wantAct, tc.wantArgs)
			}
		})
	}
}
