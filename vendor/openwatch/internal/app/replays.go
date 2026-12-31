// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"openwatch/internal/content"
	"openwatch/internal/lobby"
	"openwatch/internal/logx"
	"openwatch/internal/paths"
	"openwatch/internal/replays"
	"openwatch/internal/signin"
	"openwatch/internal/tasks"
)

// DefaultReplayPort is the View route's TCP port, next to the lobby's and the password sign-in's.
const DefaultReplayPort = 13728

// DefaultReplayMB is the replay folder's cap in MB.
const DefaultReplayMB = replays.DefaultMaxBytes >> 20

// replayShutdown is how long a stop waits for the View route's requests under way.
const replayShutdown = 2 * time.Second

// replayRoot is the URL that 51804 and the welcome name.
func replayRoot(cfg Config, host string, port int) string {
	if cfg.ReplayURL != "" {
		return cfg.ReplayURL
	}
	scheme := cfg.ReplayScheme
	if scheme == "" {
		scheme = "http"
	}
	return scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/"
}

// startReplays opens the replay folder and serves its View route on l until ctx ends; the lobby gets the store, the root
// URL and the code lookup bound. The returned channel says when the route has stopped and the index was written last.
func startReplays(ctx context.Context, cfg Config, p paths.Paths, l net.Listener, lb *lobby.Server, signIns *signin.Store, log logx.Logger) (<-chan error, error) {
	maxMB := cfg.ReplayMB
	if maxMB <= 0 {
		maxMB = DefaultReplayMB
	}
	store, err := replays.Open(p.Replays, int64(maxMB)<<20, log)
	if err != nil {
		return nil, err
	}
	sweepIncoming(p.ReplaysIncoming, log)
	port := int(addrOf(l).Port())
	root := replayRoot(cfg, Loopback, port)
	lb.Replays = lobby.Replays{Store: store, Root: root, Lookups: replays.NewLookups()}
	if cfg.ReplayURL == "" {
		lb.Replays.RootFor = func(cid uint64) string {
			host := signIns.ReferralHost(cid)
			if host == "" {
				return ""
			}
			return replayRoot(cfg, host, port)
		}
	}
	lb.PresenceRoot = func(cid uint64) string {
		if lb.Replays.RootFor != nil {
			if url := lb.Replays.RootFor(cid); url != "" {
				return url
			}
		}
		return root
	}
	mux := http.NewServeMux()
	mux.Handle("/", store.Handler())
	mux.HandleFunc("GET "+content.PresenceLabelsPath+"{locale}", servePresenceLabels)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute,
		WriteTimeout: time.Minute}
	done := make(chan error, 1)
	go func() {
		written := make(chan struct{})
		go func() {
			defer close(written)
			store.Run(ctx.Done())
		}()
		served := make(chan error, 1)
		go func() {
			served <- tasks.Run(log, "the replay route", func() error { return srv.Serve(l) })
		}()
		var err error
		select {
		case <-ctx.Done():
			stop, cancel := context.WithTimeout(context.Background(), replayShutdown)
			srv.Shutdown(stop)
			cancel()
			err = <-served
		case err = <-served:
		}
		<-written
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		if err != nil {
			err = fmt.Errorf("the replay route: %w", err)
		}
		done <- err
	}()
	count, bytes := store.Usage()
	log.Infof("[replays] %d replays (%d MB of %d) in %s; the View route at %s", count, bytes>>20, maxMB, p.Replays, root)
	return done, nil
}

// servePresenceLabels serves only the public locale table, never player activity or identities.
func servePresenceLabels(w http.ResponseWriter, r *http.Request) {
	xml := content.PresenceLabels(r.PathValue("locale"))
	if len(xml) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write(xml)
}

// sweepIncoming removes the recordings a match left unfinished in dir (a .prp.part: its server stopped or crashed before the
// file was done). It runs before this server starts a match, so no recording of its own is under way.
func sweepIncoming(dir string, log logx.Logger) {
	parts, _ := filepath.Glob(filepath.Join(dir, "*.prp.part"))
	removed := 0
	for _, f := range parts {
		if os.Remove(f) == nil {
			removed++
		}
	}
	if removed > 0 {
		log.Infof("[replays] removed %d unfinished recordings from %s", removed, dir)
	}
}
