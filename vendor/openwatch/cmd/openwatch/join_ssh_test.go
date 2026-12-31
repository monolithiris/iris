// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"context"
	"errors"
	"io"
	"testing"

	"openwatch/internal/logx"
	"openwatch/internal/signon"
)

func TestJoinThroughSSHSignsInOnLoopback(t *testing.T) {
	o, err := parseJoin([]string{"ssh://ow@vm/192.0.2.10", "--account", "A", "--ssh-key", "k"}, io.Discard)
	if err != nil || o.ssh == nil || o.server != "127.0.0.1:13726" || o.sshKey != "k" {
		t.Fatalf("parseJoin: %+v, %v", o, err)
	}
	if _, err := parseJoin([]string{"203.0.113.7", "--account", "A", "--ssh-key", "k"}, io.Discard); err == nil {
		t.Fatal("--ssh-key with a plain server was taken")
	}
	if _, err := parseJoin([]string{"ssh://ow@vm", "--account", "A"}, io.Discard); err == nil {
		t.Fatal("an ssh:// server with no target was taken")
	}
}

// A server that names no fallback is played as it is, with no probe; a probe that cannot run (here: no server to dial,
// or a disallowed non-public fallback SSH host) never stops the join, which goes on directly: only a valid probe that
// froze goes through the SSH server.
func TestOnlyAFrozenConnectionGoesThroughTheFallback(t *testing.T) {
	log := logx.New(io.Discard)
	never := func(string) (*signon.Session, error) { return nil, errors.New("no second sign-in was due") }
	for _, s := range []*signon.Session{
		{},
		{Welcome: signon.Welcome{Fallback: "ssh://ow@vm/192.0.2.10"}},
		{Welcome: signon.Welcome{Fallback: "ssh://ow@127.0.0.1/192.0.2.10"}},
		{Welcome: signon.Welcome{Fallback: "ssh://ow@192.168.1.1/192.0.2.10"}},
		{Welcome: signon.Welcome{Fallback: "ssh://ow@169.254.169.254/192.0.2.10"}},
		{Welcome: signon.Welcome{Fallback: "ssh://ow@0.0.0.0/192.0.2.10"}},
	} {
		got, tunnel, err := throughFallback(context.Background(), s, never, io.Discard, log)
		if got != s || tunnel != nil || err != nil {
			t.Fatalf("fallback %q: session %p (want %p), tunnel %v, %v", s.Welcome.Fallback, got, s, tunnel, err)
		}
	}
}
