// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"

	"openwatch/internal/signon"
	"openwatch/internal/sshtunnel"
)

func parseBindAddr(raw, label string) (netip.Addr, error) {
	addr, err := netip.ParseAddr(raw)
	if err != nil || !addr.Is4() || addr.IsMulticast() || addr == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
		return netip.Addr{}, fmt.Errorf("%s %q needs a local IPv4 address or 0.0.0.0", label, raw)
	}
	return addr, nil
}

func resolveNetwork(cfg Config) (Config, error) {
	if cfg.IngestBind == "" {
		cfg.IngestBind = Loopback
	} else if !cfg.Hosting {
		if addr, err := netip.ParseAddr(cfg.IngestBind); err != nil || !addr.IsLoopback() {
			return cfg, fmt.Errorf("--ingest-bind is only supported in host mode (openwatch serve keeps telemetry on 127.0.0.1)")
		}
		cfg.IngestBind = Loopback
	} else {
		addr, err := parseBindAddr(cfg.IngestBind, "ingest bind")
		if err != nil {
			return cfg, err
		}
		cfg.IngestBind = addr.String()
	}
	if !cfg.Hosting {
		if cfg.Bind != "" && cfg.Bind != Loopback || cfg.Advertise != "" || cfg.SourceURL != "" {
			return cfg, fmt.Errorf("remote network settings require host mode")
		}
		cfg.Bind = Loopback
		return cfg, nil
	}
	cfg.Advertise = "" // ignored; flag/env still parse
	if cfg.Bind == "" {
		cfg.Bind = net.IPv4zero.String()
	}
	bind, err := parseBindAddr(cfg.Bind, "host bind")
	if err != nil {
		return cfg, err
	}
	source, err := url.Parse(cfg.SourceURL)
	if err != nil || source.Hostname() == "" || source.User != nil || len(cfg.SourceURL) > 2048 ||
		(source.Scheme != "https" && source.Scheme != "http") {
		return cfg, fmt.Errorf("host source URL needs an http or https URL without credentials, at most 2048 bytes")
	}
	// Source URL must fit a welcome with max-length join hosts.
	welcome := signon.Welcome{
		Lobby:  net.JoinHostPort("join-host.example.invalid", "65535"),
		Game:   net.JoinHostPort("join-host.example.invalid", "65535"),
		Source: cfg.SourceURL,
	}
	if !cfg.NoReplays {
		welcome.Replay = replayRoot(cfg, "255.255.255.255", 65535)
	}
	if _, err := welcome.Bytes(); err != nil {
		return cfg, fmt.Errorf("host welcome: %w", err)
	}
	cfg.Bind = bind.String()
	if cfg.GameTCPBind != "" {
		gtb, err := parseBindAddr(cfg.GameTCPBind, "game-over-TCP bind")
		if err != nil {
			return cfg, err
		}
		cfg.GameTCPBind = gtb.String()
	}
	return cfg, nil
}

// resolveFallback checks a hosted server's SSH fallback and reads its key: the address must be an ssh:// one, the
// server must carry the game's datagrams over TCP for it, and the key must be a private key a launcher's SSH client
// reads (OpenSSH or PEM).
func resolveFallback(cfg Config) (Config, error) {
	if cfg.SSHFallback == "" {
		if cfg.SSHFallbackKey != "" {
			return cfg, errors.New("an SSH fallback key needs an SSH fallback (--ssh-fallback)")
		}
		return cfg, nil
	}
	if !cfg.Hosting {
		return cfg, errors.New("an SSH fallback is for a hosted server")
	}
	if _, ok, err := sshtunnel.Parse(cfg.SSHFallback); !ok || err != nil {
		return cfg, fmt.Errorf("SSH fallback %q: %v", cfg.SSHFallback, cmp.Or(err, errors.New("write ssh://USER@SSHHOST[:PORT]/TARGET[:PORT]")))
	}
	if cfg.GameTCPPort == 0 {
		return cfg, errors.New("an SSH fallback needs the game-over-TCP port (--game-tcp-port): the tunnel carries the game's datagrams to it")
	}
	if cfg.SSHFallbackKey == "" {
		return cfg, nil
	}
	key, err := os.ReadFile(cfg.SSHFallbackKey)
	if err != nil {
		return cfg, fmt.Errorf("SSH fallback key: %w", err)
	}
	if len(key) > signon.MaxFallbackKey || !bytes.Contains(key, []byte("PRIVATE KEY-----")) {
		return cfg, fmt.Errorf("SSH fallback key %s: not a private key file of at most %d bytes", cfg.SSHFallbackKey, signon.MaxFallbackKey)
	}
	cfg.sshFallbackKey = key
	return cfg, nil
}

// gameTCPBind is the IPv4 address GameTCPPort listens on: explicit cfg.GameTCPBind if set; Loopback without
// SSHFallback or when SSHFallback targets loopback on this host; cfg.Bind only when SSHFallback targets a non-loopback
// host (for a remote SSH relay VM, where the host firewall should restrict port 13731 to the VM).
func gameTCPBind(cfg Config) string {
	if cfg.GameTCPBind != "" {
		return cfg.GameTCPBind
	}
	if cfg.SSHFallback == "" {
		return Loopback
	}
	if addr, ok, err := sshtunnel.Parse(cfg.SSHFallback); ok && err == nil {
		if ip, perr := netip.ParseAddr(addr.Target); perr == nil && ip.IsLoopback() {
			return Loopback
		}
		if addr.Target == "localhost" {
			return Loopback
		}
	}
	return cfg.Bind
}
