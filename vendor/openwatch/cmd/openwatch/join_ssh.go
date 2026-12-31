// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"openwatch/internal/logx"
	"openwatch/internal/signon"
	"openwatch/internal/sshtunnel"
)

// throughFallback checks a direct sign-in's connection for the freeze of connections to data centres abroad (signon's
// probe) when the server names an SSH fallback, and when it froze, opens the fallback's tunnel and signs in again
// through it with signInAt. It returns the session to play with and the tunnel, nil when the direct connection holds:
// a player on any other network goes on as before, after the probe's 64 KB.
func throughFallback(ctx context.Context, session *signon.Session, signInAt func(addr string) (*signon.Session, error),
	stderr io.Writer, log logx.Logger) (*signon.Session, *sshtunnel.Tunnel, error) {
	knownHosts, _ := sshtunnel.DefaultKnownHostsFile()
	return throughFallbackWithKnownHosts(ctx, session, knownHosts, signInAt, stderr, log)
}

func throughFallbackWithKnownHosts(ctx context.Context, session *signon.Session, knownHosts string,
	signInAt func(addr string) (*signon.Session, error), stderr io.Writer, log logx.Logger) (*signon.Session, *sshtunnel.Tunnel, error) {
	if session.Welcome.Fallback == "" {
		return session, nil, nil
	}
	key, got, err := session.Probe(ctx)
	switch {
	case err == nil:
		return session, nil, nil
	case !errors.Is(err, signon.ErrFrozen):
		log.Warnf("[tunnel] The connection check did not run (%v): playing without the SSH server", err)
		return session, nil, nil
	}
	addr, ok, perr := sshtunnel.Parse(session.Welcome.Fallback)
	if !ok || perr != nil {
		return nil, nil, fmt.Errorf("the connection to the server froze, and its SSH fallback %q is no ssh:// address: %v", session.Welcome.Fallback, perr)
	}
	log.Warnf("[tunnel] The connection to the server froze after %d KB (%v): going through the SSH server %s", got>>10, err, addr.Host)
	// The freeze is TCP's: the game's UDP goes to the server's own game address first (dgramtcp.Direct), and so does
	// voice, which the tunnel carries only for a server that says it takes it.
	if knownHosts == "" {
		var khErr error
		knownHosts, khErr = sshtunnel.DefaultKnownHostsFile()
		if khErr != nil {
			log.Warnf("[tunnel] Could not resolve persistent SSH known_hosts (%v); using temporary file for this run", khErr)
		}
	}
	connectHost := ""
	if ip := session.FallbackIP(); ip.IsValid() {
		connectHost = ip.String()
	}
	tunnel, err := sshtunnel.Start(addr, sshtunnel.Options{Key: key, KnownHostsFile: knownHosts, ConnectHost: connectHost,
		DirectGame: session.Welcome.Game, NoVoice: !session.Welcome.VoiceTunnel}, stderr, log)
	if err != nil {
		return nil, nil, err
	}
	again, err := signInAt(tunnel.SignOn())
	if err == nil {
		err = tunnel.Check(again.Welcome)
	}
	if err != nil {
		tunnel.Close()
		return nil, nil, fmt.Errorf("signing in again through the SSH server: %w", err)
	}
	return again, tunnel, nil
}
