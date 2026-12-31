// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openwatch/internal/admin"
	"openwatch/internal/bnet/protocol"
	"openwatch/internal/bnet/rpc"
	"openwatch/internal/passwords"
)

// Every act the server registers has its description in actDocs, and every description names an act: Describe panics
// otherwise, which would stop the server's start.
func TestEveryActIsDescribed(t *testing.T) {
	(&Server{}).registerActs(admin.NewServer(admin.Config{}))
}

// Catches: a player's address written to the audit log beside the name.
func TestTheAuditLogHoldsNoBarredAddress(t *testing.T) {
	srv := signUpServer(t)
	dir := t.TempDir()
	acts := admin.NewServer(admin.Config{Dir: dir, Log: srv.log, Audit: srv.security.record})
	srv.registerActs(acts)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done, err := acts.Start(ctx, l)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	defer func() { cancel(); <-done }()
	// The act is refused, as the account is not banned; its entry comes before that.
	if _, err := admin.Call(dir, "account.ban-address", map[string]string{"name": "Cheater", "address": "203.0.113.7"}); err == nil {
		t.Error("an address was barred for an account that is not banned")
	}
	log, err := os.ReadFile(filepath.Join(filepath.Dir(srv.security.headFile), "audit.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "account.ban-address") || !strings.Contains(string(log), "Cheater") {
		t.Errorf("the act is not audited with its name: %q", log)
	}
	if strings.Contains(string(log), "203.0.113.7") {
		t.Errorf("the audit log holds the address: %q", log)
	}
}

// sanctionOf is a banList of one sanction for every name.
type sanctionOf passwords.Sanction

func (s sanctionOf) SanctionAnySpelling(string, time.Time) (passwords.Sanction, bool) {
	return passwords.Sanction(s), s.Banned || !s.Until.IsZero()
}

// A banned account's Battle.net sign-in is refused with the code of the banned login screen, a suspended one's with the
// suspended one's; an account that may play signs in.
func TestASanctionedSignInIsRefusedWithItsCode(t *testing.T) {
	identify := func(rpc.Peer) (string, error) { return "Ana", nil }
	until := time.Date(2026, 11, 27, 18, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		sanction passwords.Sanction
		code     uint32
	}{{passwords.Sanction{Banned: true}, protocol.ErrorAccountBanned}, {passwords.Sanction{Until: until}, protocol.ErrorAccountSuspended}} {
		_, err := refuseBanned(identify, sanctionOf(c.sanction))(rpc.Peer{})
		var refusal *rpc.Refusal
		if !errors.As(err, &refusal) || refusal.Code != c.code {
			t.Errorf("%+v: %v, want a refusal with code 0x%X", c.sanction, err, c.code)
		}
	}
	if account, err := refuseBanned(identify, sanctionOf{})(rpc.Peer{}); err != nil || account != "Ana" {
		t.Errorf("an account that may play: %q %v", account, err)
	}
}

func TestDurationArgTakesDaysAndDurations(t *testing.T) {
	for text, want := range map[string]time.Duration{"7d": 7 * 24 * time.Hour, "12h": 12 * time.Hour, "90m": 90 * time.Minute, " 1h30m ": 90 * time.Minute} {
		if got, err := durationArg(text); err != nil || got != want {
			t.Errorf("%q: %v %v, want %v", text, got, err, want)
		}
	}
	for _, text := range []string{"", "0d", "-1h", "d", "1w", "permanent", "106752d"} {
		if got, err := durationArg(text); err == nil {
			t.Errorf("%q: %v, want an error", text, got)
		}
	}
}
