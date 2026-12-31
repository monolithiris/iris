// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"bytes"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openwatch/internal/srp"
	"openwatch/internal/sshtunnel"
)

func TestResolveNetworkIgnoresAdvertise(t *testing.T) {
	cfg, err := resolveNetwork(Config{
		Hosting:   true,
		Advertise: "203.0.113.7",
		SourceURL: "https://example.org/src",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Advertise != "" {
		t.Fatalf("advertise %q, want cleared", cfg.Advertise)
	}
}

// A hosted server's game-over-TCP port (SSH tunnels) is one of its TCP ports: it may not be another's, and a server on
// loopback alone opens none.
func TestTheGameOverTCPPortIsCheckedWithTheOtherTCPPorts(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Hosting, cfg.GameTCPPort = true, DefaultGameTCPPort
	if err := checkPorts(cfg); err != nil {
		t.Fatal(err)
	}
	cfg.GameTCPPort = cfg.LobbyPort
	if err := checkPorts(cfg); err == nil {
		t.Fatal("the game-over-TCP port on the lobby's was taken")
	}
	cfg.Hosting = false
	if err := checkPorts(cfg); err != nil {
		t.Fatalf("a server that is not hosted opens no game-over-TCP port, yet: %v", err)
	}
}

// A hosted server's SSH fallback is an ssh:// address with the game-over-TCP port open, and its key a private key file;
// anything else stops the start, before a player is sent it.
func TestTheSSHFallbackIsCheckedAtStart(t *testing.T) {
	dir := t.TempDir()
	good, bad := filepath.Join(dir, "good.key"), filepath.Join(dir, "bad.key")
	if err := os.WriteFile(good, []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nAAAA\n-----END OPENSSH PRIVATE KEY-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("ssh-ed25519 AAAA public"), 0o600); err != nil {
		t.Fatal(err)
	}
	host := DefaultConfig()
	host.Hosting, host.GameTCPPort, host.SSHFallback = true, DefaultGameTCPPort, "ssh://owtunnel@203.0.113.7/192.0.2.10"
	if cfg, err := resolveFallback(host); err != nil || cfg.sshFallbackKey != nil {
		t.Fatalf("no key: %v, key %q", err, cfg.sshFallbackKey)
	}
	withKey := host
	withKey.SSHFallbackKey = good
	if cfg, err := resolveFallback(withKey); err != nil || !strings.HasPrefix(string(cfg.sshFallbackKey), "-----BEGIN OPENSSH") {
		t.Fatalf("a good key: %v, key %q", err, cfg.sshFallbackKey)
	}
	for name, change := range map[string]func(*Config){
		"not hosted":          func(c *Config) { c.Hosting = false },
		"no ssh:// address":   func(c *Config) { c.SSHFallback = "203.0.113.7:22" },
		"an option as a host": func(c *Config) { c.SSHFallback = "ssh://owtunnel@-oProxyCommand=x/h" },
		"no game over TCP":    func(c *Config) { c.GameTCPPort = 0 },
		"a public key":        func(c *Config) { c.SSHFallbackKey = bad },
		"no key file":         func(c *Config) { c.SSHFallbackKey = filepath.Join(dir, "none") },
		"a key, no fallback":  func(c *Config) { c.SSHFallback, c.SSHFallbackKey = "", good },
	} {
		cfg := host
		change(&cfg)
		if _, err := resolveFallback(cfg); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

// The tunnel forwards the server's default ports: its own copy of them is the server's.
func TestTheTunnelsPortsAreTheServersDefaults(t *testing.T) {
	a, _, err := sshtunnel.Parse("ssh://ow@vm/192.0.2.10")
	if err != nil {
		t.Fatal(err)
	}
	if a.SignOn != DefaultSignOnPort || a.Lobby != DefaultLobbyPort || a.Replays != DefaultReplayPort || a.GameTCP != DefaultGameTCPPort ||
		a.Game != DefaultGamePort {
		t.Fatalf("the tunnel's ports %+v are not the server's defaults", a)
	}
}

func TestGameTCPBindStaysOnLoopbackWithoutSSHFallback(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Hosting = true
	cfg.Bind = "0.0.0.0"
	cfg.GameTCPPort = DefaultGameTCPPort

	if got := gameTCPBind(cfg); got != Loopback {
		t.Fatalf("gameTCPBind without SSH fallback = %q; want %q", got, Loopback)
	}
	cfg.SSHFallback = "ssh://owtunnel@203.0.113.7/127.0.0.1"
	if got := gameTCPBind(cfg); got != Loopback {
		t.Fatalf("gameTCPBind with loopback SSH fallback target = %q; want %q", got, Loopback)
	}
	cfg.SSHFallback = "ssh://owtunnel@203.0.113.7/192.0.2.10"
	if got := gameTCPBind(cfg); got != "0.0.0.0" {
		t.Fatalf("gameTCPBind with remote SSH fallback target = %q; want %q", got, "0.0.0.0")
	}
	cfg.GameTCPBind = "10.0.0.5"
	if got := gameTCPBind(cfg); got != "10.0.0.5" {
		t.Fatalf("gameTCPBind with explicit GameTCPBind = %q; want %q", got, "10.0.0.5")
	}
}

func TestSignUpCreateRejectsInvalidSRPVerifierBeforeWritingState(t *testing.T) {
	goodSalt := bytes.Repeat([]byte{0x11}, 16)
	vOne := make([]byte, 384)
	vOne[len(vOne)-1] = 1
	cases := []struct {
		name string
		v    srp.Verifier
	}{
		{"V=0", srp.Verifier{Salt: goodSalt, V: make([]byte, 384), Iterations: srp.AbsoluteMinIterations}},
		{"V=1", srp.Verifier{Salt: goodSalt, V: vOne, Iterations: srp.AbsoluteMinIterations}},
		{"V>=N", srp.Verifier{Salt: goodSalt, V: bytes.Repeat([]byte{0xFF}, 384), Iterations: srp.AbsoluteMinIterations}},
		{"short V", srp.Verifier{Salt: goodSalt, V: []byte{2, 3, 4}, Iterations: srp.AbsoluteMinIterations}},
		{"short salt", srp.Verifier{Salt: []byte{1, 2, 3}, V: bytes.Repeat([]byte{0x02}, 384), Iterations: srp.AbsoluteMinIterations}},
		{"low iterations", srp.Verifier{Salt: goodSalt, V: bytes.Repeat([]byte{0x02}, 384), Iterations: srp.AbsoluteMinIterations - 1}},
		{"high iterations", srp.Verifier{Salt: goodSalt, V: bytes.Repeat([]byte{0x02}, 384), Iterations: srp.MaxIterations + 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := signUpServer(t)
			u := &signUps{srv: srv}
			if err := u.Create("Tracer", tc.v); err == nil {
				t.Fatalf("Create(%s) succeeded; want error", tc.name)
			}
			if srv.security.passwords.Known("Tracer") {
				t.Fatalf("Create(%s) wrote password record on invalid verifier", tc.name)
			}
			entries, err := os.ReadDir(filepath.Join(filepath.Dir(srv.security.headFile), "profiles"))
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 0 {
				t.Fatalf("Create(%s) created %d profile file(s) before validating verifier", tc.name, len(entries))
			}
			auditRaw, err := os.ReadFile(filepath.Join(filepath.Dir(srv.security.headFile), "audit.log"))
			if err != nil {
				t.Fatal(err)
			}
			if len(auditRaw) != 0 {
				t.Fatalf("Create(%s) wrote audit log entry before validating verifier: %q", tc.name, auditRaw)
			}
		})
	}
	// Sanity check: a valid verifier still succeeds.
	srv := signUpServer(t)
	u := &signUps{srv: srv}
	valid, err := srp.NewVerifier(rand.Reader, "Tracer", []byte("correct horse"), srp.AbsoluteMinIterations)
	if err != nil {
		t.Fatal(err)
	}
	if err := u.Create("Tracer", valid); err != nil {
		t.Fatalf("Create(valid) failed: %v", err)
	}
}

type rejectAdmitGames struct{}

func (rejectAdmitGames) Account(net.Conn) (string, error) { return "", errors.New("not game") }
func (rejectAdmitGames) Admit(net.Conn) error             { return errors.New("not game") }

func TestLobbyAdmitDisabledWhenHosting(t *testing.T) {
	if fn := lobbyAdmitFor(Config{Hosting: false}, rejectAdmitGames{}); fn == nil {
		t.Fatal("non-hosting serve must keep lobby Admit enforced")
	}
	if fn := lobbyAdmitFor(Config{Hosting: true}, rejectAdmitGames{}); fn != nil {
		t.Fatal("hosted server must omit local process-image Admit on lobby so local launcher probes and lobby proxy work")
	}
}
