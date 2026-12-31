// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openwatch/internal/admin"
	"openwatch/internal/audit"
	"openwatch/internal/game/match"
	"openwatch/internal/game/server"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/logx"
	"openwatch/internal/switches"
)

// A bad network set in one run is not set again at the next start: an operator file that still holds one (written before this
// rule) leaves it off, and the other settings it holds are applied.
func TestTheBadNetworkDoesNotOutliveItsRun(t *testing.T) {
	sw := switches.New(match.SwitchNames())
	kept := keptFile{Settings: map[string]string{server.EnvNetSim: "150,30,0.03", server.EnvTickCatchUp: "on"}}
	kept.applySettings(sw, logx.New(io.Discard))
	if v := sw.Lookup(server.EnvNetSim); v != "" {
		t.Errorf("%s is %q after a restart, want it off", server.EnvNetSim, v)
	}
	if v := sw.Lookup(server.EnvTickCatchUp); v != "on" {
		t.Errorf("%s is %q after a restart, want the kept on", server.EnvTickCatchUp, v)
	}
}

// quietEnv is the matchmaker's env as far as New and the operator file need it: its warnings.
type quietEnv struct{ matchmaker.Env }

func (quietEnv) Warnf(string, ...any) {}

// The operator's login limit is kept across a restart and goes over the command line's, a kept 0 (no limit) too; with
// none kept, the command line's is the limit.
func TestTheLoginLimitIsKeptAcrossARestart(t *testing.T) {
	log := logx.New(io.Discard)
	path := filepath.Join(t.TempDir(), "operator.json")
	if got := readKept(path, log).loginLimit(50); got != 50 {
		t.Fatalf("no file: limit %d, want the command line's 50", got)
	}
	k := &keeper{path: path, sw: switches.New(nil), mm: matchmaker.New(quietEnv{}, nil, nil, matchmaker.Settings{})}
	for _, limit := range []int{7, 0} {
		if err := k.setLoginLimit(limit); err != nil {
			t.Fatal(err)
		}
		if got := readKept(path, log).loginLimit(50); got != limit {
			t.Errorf("kept %d: limit %d after a restart", limit, got)
		}
	}
}

func TestSignUpCodeSwitchIsRedactedInAuditAndLogs(t *testing.T) {
	dir := t.TempDir()
	var logBuf bytes.Buffer
	log := logx.New(&logBuf)
	aud, err := audit.Open(filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer aud.Close()

	sw := switches.New([]string{SignUpSwitch})
	k := &keeper{path: filepath.Join(dir, "operator.json"), sw: sw, mm: matchmaker.New(quietEnv{}, nil, nil, matchmaker.Settings{})}
	srv := &Server{switches: sw, kept: k, log: log}
	as := admin.NewServer(admin.Config{
		Dir: dir,
		Log: log,
		Audit: func(actor, act string, args map[string]string) error {
			_, err := aud.Append(actor, act, args)
			return err
		},
	})
	srv.registerAdminActs(as)
	as.HandleAuditedRedacted("switch.set", func(args map[string]string) (any, error) {
		if err := sw.Set(args["name"], args["value"]); err != nil {
			return nil, err
		}
		return "set", k.save()
	}, redactSwitchAudit, "name", "value")

	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done, err := as.Start(ctx, l)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); <-done }()

	// A 64-hex-character strong invite secret must succeed (not rejected by audit.secretValue) and never appear in logs.
	secret := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if _, err := admin.Call(dir, "switch.set", map[string]string{"name": SignUpSwitch, "value": secret}); err != nil {
		t.Fatalf("switch.set with 64-hex invite code failed: %v", err)
	}
	rawReply, err := admin.Call(dir, "setting.set", map[string]string{"name": SignUpSwitch, "value": secret})
	if err != nil {
		t.Fatalf("setting.set with 64-hex invite code failed: %v", err)
	}
	if strings.Contains(string(rawReply), secret) {
		t.Fatalf("setting.set reply leaked signup code: %s", rawReply)
	}
	rawSettings, err := admin.Call(dir, "settings", nil)
	if err != nil {
		t.Fatalf("settings call failed: %v", err)
	}
	if strings.Contains(string(rawSettings), secret) {
		t.Fatalf("settings reply leaked signup code: %s", rawSettings)
	}
	for _, r := range srv.settingRows() {
		if r.Name == SignUpSwitch && r.Value != "<set>" {
			t.Fatalf("settingRows did not mask SignUpSwitch: %+v", r)
		}
	}
	if sw.Lookup(SignUpSwitch) != secret {
		t.Fatalf("switch value = %q, want secret", sw.Lookup(SignUpSwitch))
	}
	if strings.Contains(logBuf.String(), secret) {
		t.Fatalf("server log leaked signup code: %s", logBuf.String())
	}
	if !strings.Contains(logBuf.String(), `value="<set>"`) {
		t.Fatalf("server log missing redacted marker: %s", logBuf.String())
	}
	rawAudit, err := os.ReadFile(filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawAudit), secret) {
		t.Fatalf("audit.jsonl leaked signup code: %s", rawAudit)
	}
	if !strings.Contains(string(rawAudit), `"<set>"`) {
		t.Fatalf("audit.jsonl missing redacted marker: %s", rawAudit)
	}
}
