// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/netip"
	"strings"
	"testing"
	"time"

	"openwatch/internal/logx"
	"openwatch/internal/signon"
)

func TestJoinResolveIntegrityConsentNonInteractiveAndInteractive(t *testing.T) {
	oldInteractive := isInteractiveInput
	t.Cleanup(func() { isInteractiveInput = oldInteractive })

	disc := signon.IntegrityDisclosure{
		Version:       1,
		Mode:          "enforce",
		PollSeconds:   60,
		RetentionDays: 14,
		Scope: signon.IntegrityScope{
			CleanInstall: true,
			Modules:      true,
			WindowHashes: true,
		},
	}
	disc.Digest = disc.ComputeDigest()
	server := "play.example:13726"

	t.Run("non-interactive without flag refuses and prints digest", func(t *testing.T) {
		isInteractiveInput = func(io.Reader) bool { return false }
		storePath := integrityConsentPath(t.TempDir())
		var out bytes.Buffer
		err := resolveJoinIntegrityConsent(server, disc, joinOptions{}, joinEnvironment{}, storePath, strings.NewReader(""), &out, logx.New(io.Discard))
		if err == nil || !strings.Contains(err.Error(), disc.Digest) {
			t.Fatalf("err = %v, want digest guidance", err)
		}
		if !strings.Contains(out.String(), "never sent in plaintext") {
			t.Fatalf("disclosure output missing window-hash note:\n%s", out.String())
		}
	})

	t.Run("non-interactive rejects --accept-integrity=yes", func(t *testing.T) {
		isInteractiveInput = func(io.Reader) bool { return false }
		storePath := integrityConsentPath(t.TempDir())
		var out bytes.Buffer
		err := resolveJoinIntegrityConsent(server, disc, joinOptions{acceptIntegrity: "yes"}, joinEnvironment{}, storePath, strings.NewReader(""), &out, logx.New(io.Discard))
		if err == nil || !strings.Contains(err.Error(), "interactive") {
			t.Fatalf("non-interactive yes err = %v, want interactive-only error", err)
		}
	})

	t.Run("non-interactive rejects mismatched digest", func(t *testing.T) {
		isInteractiveInput = func(io.Reader) bool { return false }
		storePath := integrityConsentPath(t.TempDir())
		var out bytes.Buffer
		err := resolveJoinIntegrityConsent(server, disc, joinOptions{acceptIntegrity: strings.Repeat("0", 16)}, joinEnvironment{}, storePath, strings.NewReader(""), &out, logx.New(io.Discard))
		if err == nil || !strings.Contains(err.Error(), "does not match") {
			t.Fatalf("mismatched digest err = %v", err)
		}
	})

	t.Run("non-interactive accepts pinned digest prefix and caches consent", func(t *testing.T) {
		isInteractiveInput = func(io.Reader) bool { return false }
		storePath := integrityConsentPath(t.TempDir())
		var out bytes.Buffer
		err := resolveJoinIntegrityConsent(server, disc, joinOptions{acceptIntegrity: disc.Digest[:16]}, joinEnvironment{}, storePath, strings.NewReader(""), &out, logx.New(io.Discard))
		if err != nil {
			t.Fatalf("pinned digest prefix failed: %v", err)
		}
		// Subsequent run reuses stored consent without needing the flag.
		if err := resolveJoinIntegrityConsent(server, disc, joinOptions{}, joinEnvironment{}, storePath, strings.NewReader(""), &out, logx.New(io.Discard)); err != nil {
			t.Fatalf("stored consent reuse failed: %v", err)
		}
		// Scope/digest change invalidates stored consent.
		changed := disc
		changed.Scope.Handles = true
		changed.Digest = changed.ComputeDigest()
		if err := resolveJoinIntegrityConsent(server, changed, joinOptions{}, joinEnvironment{}, storePath, strings.NewReader(""), &out, logx.New(io.Discard)); err == nil {
			t.Fatal("changed digest unexpectedly reused old consent")
		}
	})

	t.Run("interactive prompt accepts yes and declines anything else", func(t *testing.T) {
		isInteractiveInput = func(io.Reader) bool { return true }
		storePath := integrityConsentPath(t.TempDir())
		var out bytes.Buffer
		if err := resolveJoinIntegrityConsent(server, disc, joinOptions{}, joinEnvironment{}, storePath, strings.NewReader("no\n"), &out, logx.New(io.Discard)); err == nil {
			t.Fatal("typing 'no' should decline consent")
		}
		if err := resolveJoinIntegrityConsent(server, disc, joinOptions{}, joinEnvironment{}, storePath, strings.NewReader("yes\n"), &out, logx.New(io.Discard)); err != nil {
			t.Fatalf("typing 'yes' failed: %v", err)
		}
	})
}

func TestParseJoinAcceptIntegrityFlag(t *testing.T) {
	o, err := parseJoin([]string{"192.0.2.10", "--account", "Alice", "--accept-integrity", "0123456789abcdef"}, io.Discard)
	if err != nil || o.acceptIntegrity != "0123456789abcdef" {
		t.Fatalf("parseJoin: %+v, %v", o, err)
	}
}

type fakeTimeoutErr struct{}

func (fakeTimeoutErr) Error() string   { return "i/o timeout" }
func (fakeTimeoutErr) Timeout() bool   { return true }
func (fakeTimeoutErr) Temporary() bool { return true }

func TestFetchCleanPolicyWaitsAndRetriesWhileServerHashes(t *testing.T) {
	oldWait, oldRetry, oldProgress := cleanPolicyWaitTimeout, cleanPolicyRetryInterval, cleanPolicyProgressEvery
	t.Cleanup(func() {
		cleanPolicyWaitTimeout, cleanPolicyRetryInterval, cleanPolicyProgressEvery = oldWait, oldRetry, oldProgress
	})
	cleanPolicyWaitTimeout = 2 * time.Second
	cleanPolicyRetryInterval = 5 * time.Millisecond
	cleanPolicyProgressEvery = 10 * time.Millisecond

	t.Run("retries pending and timeout then succeeds", func(t *testing.T) {
		want := []byte(`{"version":3,"build":"1.0.0.1"}`)
		attempts := 0
		var buf bytes.Buffer
		got, err := fetchCleanPolicy(context.Background(), func(context.Context) ([]byte, error) {
			attempts++
			switch attempts {
			case 1, 2:
				return nil, signon.ErrPolicyPending
			case 3:
				return nil, fakeTimeoutErr{}
			default:
				return want, nil
			}
		}, logx.New(&buf))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("fetchCleanPolicy = %q, %v (attempts=%d)", got, err, attempts)
		}
		if attempts != 4 {
			t.Fatalf("attempts = %d, want 4", attempts)
		}
		if !strings.Contains(buf.String(), "still hashing") {
			t.Fatalf("expected waiting log, got:\n%s", buf.String())
		}
	})

	t.Run("does not retry non-timeout refusal", func(t *testing.T) {
		attempts := 0
		_, err := fetchCleanPolicy(context.Background(), func(context.Context) ([]byte, error) {
			attempts++
			return nil, signon.ErrNoPolicy
		}, logx.New(io.Discard))
		if !errors.Is(err, signon.ErrNoPolicy) || attempts != 1 {
			t.Fatalf("got err=%v attempts=%d, want ErrNoPolicy on 1 attempt", err, attempts)
		}
	})

	t.Run("stops on overall wait timeout", func(t *testing.T) {
		cleanPolicyWaitTimeout = 25 * time.Millisecond
		_, err := fetchCleanPolicy(context.Background(), func(context.Context) ([]byte, error) {
			return nil, signon.ErrPolicyPending
		}, logx.New(io.Discard))
		if err == nil || !strings.Contains(err.Error(), "timed out waiting") {
			t.Fatalf("got err=%v, want wait timeout error", err)
		}
	})
}

func TestJoinConfigGuardsWelcomeLobbyAndGameAllowList(t *testing.T) {
	treatAsPublic(t, "203.0.113.0/24")
	replaceInterfaces(t, "192.168.1.50", "203.0.113.99")

	opts, err := parseJoin([]string{"203.0.113.10", "--account", "Alice"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	remote := netip.MustParseAddr("203.0.113.10")
	lan := netip.MustParseAddr("10.0.0.7")
	loop := netip.MustParseAddr("127.0.0.1")

	for _, tc := range []struct {
		name    string
		reached netip.Addr
		welcome signon.Welcome
		wantOK  bool
	}{
		{
			name:    "remote matching reached allowed",
			reached: remote,
			welcome: signon.Welcome{Lobby: "203.0.113.10:13724", Game: "203.0.113.10:13730"},
			wantOK:  true,
		},
		{
			name:    "remote other public IP allowed",
			reached: remote,
			welcome: signon.Welcome{Lobby: "203.0.113.10:13724", Game: "203.0.113.20:13730"},
			wantOK:  true,
		},
		{
			name:    "remote loopback lobby rejected",
			reached: remote,
			welcome: signon.Welcome{Lobby: "127.0.0.1:8080", Game: "203.0.113.10:13730"},
			wantOK:  false,
		},
		{
			name:    "remote loopback game rejected",
			reached: remote,
			welcome: signon.Welcome{Lobby: "203.0.113.10:13724", Game: "127.0.0.1:13730"},
			wantOK:  false,
		},
		{
			name:    "remote thisPC private IP rejected",
			reached: remote,
			welcome: signon.Welcome{Lobby: "192.168.1.50:13724", Game: "203.0.113.10:13730"},
			wantOK:  false,
		},
		{
			name:    "remote thisPC public IP rejected",
			reached: remote,
			welcome: signon.Welcome{Lobby: "203.0.113.99:13724", Game: "203.0.113.10:13730"},
			wantOK:  false,
		},
		{
			name:    "remote private LAN lobby rejected",
			reached: remote,
			welcome: signon.Welcome{Lobby: "10.0.0.8:13724", Game: "203.0.113.10:13730"},
			wantOK:  false,
		},
		{
			name:    "remote private LAN game rejected",
			reached: remote,
			welcome: signon.Welcome{Lobby: "203.0.113.10:13724", Game: "192.168.1.1:13730"},
			wantOK:  false,
		},
		{
			name:    "remote CGNAT rejected",
			reached: remote,
			welcome: signon.Welcome{Lobby: "100.64.0.1:13724", Game: "203.0.113.10:13730"},
			wantOK:  false,
		},
		{
			name:    "remote link-local rejected",
			reached: remote,
			welcome: signon.Welcome{Lobby: "169.254.169.254:80", Game: "203.0.113.10:13730"},
			wantOK:  false,
		},
		{
			name:    "remote unspecified rejected",
			reached: remote,
			welcome: signon.Welcome{Lobby: "0.0.0.0:13724", Game: "203.0.113.10:13730"},
			wantOK:  false,
		},
		{
			name:    "LAN server matching reached allowed",
			reached: lan,
			welcome: signon.Welcome{Lobby: "10.0.0.7:13724", Game: "10.0.0.7:13730"},
			wantOK:  true,
		},
		{
			name:    "LAN server different private IP rejected",
			reached: lan,
			welcome: signon.Welcome{Lobby: "10.0.0.8:13724", Game: "10.0.0.7:13730"},
			wantOK:  false,
		},
		{
			name:    "LAN server loopback rejected",
			reached: lan,
			welcome: signon.Welcome{Lobby: "127.0.0.1:13724", Game: "10.0.0.7:13730"},
			wantOK:  false,
		},
		{
			name:    "loopback server allows loopback and thisPC",
			reached: loop,
			welcome: signon.Welcome{Lobby: "127.0.0.1:13724", Game: "192.168.1.50:13730"},
			wantOK:  true,
		},
		{
			name:    "loopback server rejects unrelated private IP",
			reached: loop,
			welcome: signon.Welcome{Lobby: "127.0.0.1:13724", Game: "10.0.0.8:13730"},
			wantOK:  false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := opts.joinConfig("client.exe", "openwatch.dll", "", "enUS", tc.welcome, tc.reached)
			if tc.wantOK && err != nil {
				t.Fatalf("joinConfig(%+v, %v) failed: %v", tc.welcome, tc.reached, err)
			}
			if !tc.wantOK && err == nil {
				t.Fatalf("joinConfig(%+v, %v) unexpectedly allowed: %+v", tc.welcome, tc.reached, cfg.Request.Allow)
			}
		})
	}
}
