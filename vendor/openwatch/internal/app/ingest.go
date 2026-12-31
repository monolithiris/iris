// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"time"

	"openwatch/internal/ingest"
	"openwatch/internal/logx"
	"openwatch/internal/tasks"
	"openwatch/internal/telemetry"
)

// DefaultIngestPort is the telemetry route's TCP port, next to the password sign-in's.
const DefaultIngestPort = 13727

// IngestLogRetention bounds the daily telemetry ingest files when an operator
// explicitly enables saving via --ingest-save.
var IngestLogRetention = telemetry.Kept{MaxAge: 14 * 24 * time.Hour, MaxBytes: 64 << 20}

// openIngestLog opens a privacy-bounded daily telemetry log (mode 0600) via
// telemetry.OpenKept when save is true. When save is false (the privacy-safe
// default), it returns (nil, nil) so the ingest handler returns HTTP 200 OK
// without writing hardware specifications, host info, or sender IPs to disk.
func openIngestLog(logDir string, save bool) (*telemetry.Log, error) {
	if !save {
		return nil, nil
	}
	return telemetry.OpenKept(filepath.Join(logDir, "ingest"), "ingest", IngestLogRetention, time.Now)
}

// startIngest serves the telemetry route on l until ctx ends. Loopback connections are admitted only from a registered
// game process; non-loopback connections (when hosting with a non-loopback IngestBind) are admitted and tagged by peer
// address. When certFile and keyFile are set, HTTPS is served without modifying OS certificate stores.
func startIngest(ctx context.Context, l net.Listener, certFile, keyFile string, games Games, reports *telemetry.Log, log logx.Logger) (<-chan error, error) {
	var tlsCfg *tls.Config
	scheme := "http"
	if certFile != "" || keyFile != "" {
		cert, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			_ = l.Close()
			return nil, fmt.Errorf("the telemetry route TLS keypair: %w", err)
		}
		tlsCfg = &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		}
		scheme = "https"
	}
	srv := &http.Server{
		Handler:           &ingest.Handler{Log: reports, Discard: reports == nil, Account: games.Account, Logf: log.Infof},
		ConnContext:       ingest.ConnContext,
		TLSConfig:         tlsCfg,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       time.Minute,
		IdleTimeout:       time.Minute,
		WriteTimeout:      time.Minute,
	}
	al := admitted{Listener: l, admit: admitIngest(games)}
	done := make(chan error, 1)
	go func() {
		served := make(chan error, 1)
		go func() {
			served <- tasks.Run(log, "the telemetry route", func() error {
				if tlsCfg != nil {
					return srv.ServeTLS(al, "", "")
				}
				return srv.Serve(al)
			})
		}()
		var err error
		select {
		case <-ctx.Done():
			_ = srv.Close()
			err = <-served
		case err = <-served:
		}
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		if err != nil {
			err = fmt.Errorf("the telemetry route: %w", err)
		}
		done <- err
	}()
	if reports == nil {
		log.Infof("[ingest] the telemetry route (%s) at %s (discard mode; pass --ingest-save to persist)", scheme, l.Addr())
	} else {
		log.Infof("[ingest] the telemetry route (%s) at %s (saving enabled)", scheme, l.Addr())
	}
	return done, nil
}

func admitIngest(games Games) func(net.Conn) error {
	local := admit(games)
	return func(conn net.Conn) error {
		if addr, ok := conn.RemoteAddr().(*net.TCPAddr); ok && addr.IP != nil && addr.IP.IsLoopback() {
			return local(conn)
		}
		return nil
	}
}

// admitted is a listener that closes each connection admit refuses.
type admitted struct {
	net.Listener
	admit func(net.Conn) error
}

func (a admitted) Accept() (net.Conn, error) {
	for {
		conn, err := a.Listener.Accept()
		if err != nil || a.admit(conn) == nil {
			return conn, err
		}
		conn.Close()
	}
}
