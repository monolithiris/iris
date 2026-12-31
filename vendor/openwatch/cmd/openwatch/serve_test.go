// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"bytes"
	"context"
	"flag"
	"testing"
	"time"

	"openwatch/internal/app"
	"openwatch/internal/content"
	"openwatch/internal/lobby"
	"openwatch/internal/rewards"
)

// TestServeTakesTheCorrectionModes: --correction takes server, always and off (and nothing: the default) and refuses any
// other word before anything is read.
func TestServeTakesTheCorrectionModes(t *testing.T) {
	t.Parallel()
	cfg := app.DefaultConfig()
	cfg.LoginSet = content.FullLogin
	for _, word := range []string{"", "server", "always", "off"} {
		cfg.Correction = word
		if err := checkFlags(cfg); err != nil {
			t.Errorf("--correction %q: %v", word, err)
		}
	}
	cfg.Correction = "walked"
	if err := checkFlags(cfg); err == nil {
		t.Error("--correction walked: taken")
	}
}

func TestServeTakesAMemoryFromTwoGB(t *testing.T) {
	t.Parallel()
	cfg := app.DefaultConfig()
	cfg.LoginSet = content.FullLogin
	for size, taken := range map[int]bool{0: true, 1: false, 2: true, 64: true, -1: false} {
		cfg.MaxRAM = size
		if err := checkFlags(cfg); (err == nil) != taken {
			t.Errorf("--max-ram %d: %v", size, err)
		}
	}
}

func TestServeRejectsMismatchedIngestCert(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	if code := serve(context.Background(), []string{"--ingest-cert", "cert.pem"}, &stdout, &stderr); code != 2 {
		t.Fatalf("cert-only code = %d, stderr = %q, want 2", code, stderr.String())
	}
}

func TestServeIntegrityFlagsValidation(t *testing.T) {
	t.Parallel()
	parse := func(args ...string) (app.Config, error) {
		cfg := app.DefaultConfig()
		fs := flag.NewFlagSet("test", flag.ContinueOnError)
		done := integrityFlags(fs, &cfg)
		if err := fs.Parse(args); err != nil {
			return cfg, err
		}
		return cfg, done()
	}

	if cfg, err := parse(); err != nil || cfg.IntegrityMode != lobby.IntegrityEnforce {
		t.Fatalf("default integrity: cfg=%+v err=%v, want enforce", cfg, err)
	}
	if cfg, err := parse("--integrity=off"); err != nil || cfg.IntegrityMode != lobby.IntegrityOff {
		t.Fatalf("explicit --integrity=off: cfg=%+v err=%v", cfg, err)
	}
	if _, err := parse("--integrity=bogus"); err == nil {
		t.Fatal("invalid --integrity mode accepted")
	}
	if _, err := parse("--integrity=off", "--integrity-poll=30s"); err == nil {
		t.Fatal("--integrity-poll with --integrity=off accepted")
	}
	if _, err := parse("--integrity=log", "--integrity-poll=2s"); err == nil {
		t.Fatal("--integrity-poll below minimum accepted")
	}
	if _, err := parse("--integrity=enforce", "--integrity-handles"); err == nil {
		t.Fatal("--integrity-handles without --integrity-denylist accepted")
	}
	if _, err := parse("--integrity=enforce", "--integrity-denylist=tool.exe"); err == nil {
		t.Fatal("--integrity-denylist without --integrity-handles accepted")
	}
	if _, err := parse("--integrity=enforce", "--integrity-handles", "--integrity-denylist=C:\\dir\\tool.exe"); err == nil {
		t.Fatal("--integrity-denylist with path separator accepted")
	}
	if _, err := parse("--integrity=enforce", "--integrity-strict-dll"); err == nil {
		t.Fatal("--integrity-strict-dll without --dll accepted")
	}
	// Plaintext window flag must not exist.
	if _, err := parse("--integrity=log", "--integrity-window-hash-only=false"); err == nil {
		t.Fatal("plaintext --integrity-window-hash-only flag must not exist")
	}

	cfg, err := parse(
		"--integrity=enforce",
		"--integrity-poll=30s",
		"--integrity-handles",
		"--integrity-denylist=SampleTool.exe",
		"--integrity-window=ToolClass|SampleTitle",
		"--integrity-window=OnlyTitle",
		"--integrity-strict-dll",
		"--dll=release/openwatch.dll",
		"--dll=alt/openwatch.dll",
	)
	if err != nil {
		t.Fatalf("valid integrity flags rejected: %v", err)
	}
	if cfg.IntegrityMode != lobby.IntegrityEnforce || cfg.IntegrityPoll != 30*time.Second || !cfg.IntegrityHandles || !cfg.IntegrityStrictDLL {
		t.Fatalf("unexpected integrity config: %+v", cfg)
	}
	if len(cfg.IntegrityDenylist) != 1 || cfg.IntegrityDenylist[0] != "sampletool.exe" {
		t.Fatalf("denylist = %v, want [sampletool.exe]", cfg.IntegrityDenylist)
	}
	if len(cfg.IntegrityWindowRules) != 2 || cfg.IntegrityWindowRules[0].Class != "ToolClass" || cfg.IntegrityWindowRules[0].Title != "SampleTitle" || cfg.IntegrityWindowRules[1].Class != "" || cfg.IntegrityWindowRules[1].Title != "OnlyTitle" {
		t.Fatalf("window rules = %+v", cfg.IntegrityWindowRules)
	}
	if len(cfg.DLL) != 2 {
		t.Fatalf("dll list = %v, want 2 entries", cfg.DLL)
	}
}

func TestServeAndPlayEconomyFlagsValidation(t *testing.T) {
	t.Parallel()
	cfg := app.DefaultConfig()
	cfg.LoginSet = content.FullLogin
	cfg.EconomyMode = rewards.ModeProgression
	cfg.XPMultiplier = 2.5
	cfg.IngestSave = true
	if err := checkFlags(cfg); err != nil {
		t.Fatalf("valid economy flags rejected: %v", err)
	}
	cfg.EconomyMode = "commercial"
	if err := checkFlags(cfg); err == nil {
		t.Fatal("invalid --economy mode accepted")
	}
	cfg.EconomyMode = rewards.ModeSandbox
	cfg.XPMultiplier = 25.0
	if err := checkFlags(cfg); err == nil {
		t.Fatal("out-of-range --xp-multiplier accepted")
	}

	opts, err := parsePlay([]string{"--economy=progression", "--xp-multiplier=2.0", "--ingest-save"}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("parsePlay valid economy flags: %v", err)
	}
	srvCfg := opts.serverConfig("client.exe")
	if srvCfg.EconomyMode != rewards.ModeProgression || srvCfg.XPMultiplier != 2.0 || !srvCfg.IngestSave {
		t.Fatalf("play serverConfig = %+v", srvCfg)
	}
	if _, err := parsePlay([]string{"--no-server", "--economy=progression"}, &bytes.Buffer{}); err == nil {
		t.Fatal("--economy with --no-server must be rejected")
	}
}
