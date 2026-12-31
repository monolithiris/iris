// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package stall holds the client's Battle.net dial open.
//
// The client dials the address of its --BNetServer option. The stall accepts and holds the connection open
// without answering, so the client's TLS stream stays alive until the relay in the game swaps it for a
// plaintext pipe to the RPC server.
package stall

import (
	"context"
	"fmt"
	"io"
	"net"
	"sync"

	"openwatch/internal/logx"
	"openwatch/internal/tasks"
)

// DefaultMaxConns is how many dials are held at once when the Config does not say.
const DefaultMaxConns = 32

// Config is how the stall runs.
type Config struct {
	OnHold   func(bool) // true when a local connection is held, false when it closes
	MaxConns int        // dials held at once; one beyond it is closed at once
	// Admit, when set, is asked about each dial before it is held: an error closes the dial at once, without a
	// slot, as a dial that is not the game's has nothing to wait for. The error says whose dial it was.
	Admit func(net.Conn) error
	Log   logx.Logger
}

// Serve accepts connections on l and holds each open, discarding what it sends, until the client closes it or
// ctx ends. It returns once every held connection is closed: nil when ctx ended, else the listener's error.
func Serve(ctx context.Context, l net.Listener, cfg Config) error {
	if cfg.MaxConns <= 0 {
		cfg.MaxConns = DefaultMaxConns
	}
	if cfg.Log == nil {
		cfg.Log = discard{}
	}
	var (
		mu       sync.Mutex
		held     = map[net.Conn]struct{}{}
		stopped  bool
		wg       sync.WaitGroup
		refusals logx.Limiter
	)
	closeAll := func() {
		l.Close()
		mu.Lock()
		defer mu.Unlock()
		stopped = true
		for conn := range held {
			conn.Close()
		}
	}
	// take gives a dial a slot, or closes it when the stall is full or stopping.
	take := func(conn net.Conn) bool {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case stopped:
		case len(held) >= cfg.MaxConns:
			if n := refusals.Hit("full"); n > 0 {
				cfg.Log.Warnf("[stall] %s refused: %d dials are held already (x%d)", conn.RemoteAddr(), len(held), n)
			}
		default:
			held[conn] = struct{}{}
			return true
		}
		conn.Close()
		return false
	}
	stop := context.AfterFunc(ctx, closeAll)
	defer stop()
	cfg.Log.Infof("[stall] holding client dials on %s", l.Addr())
	for {
		conn, err := l.Accept()
		if err != nil {
			closeAll()
			wg.Wait()
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("stall: %w", err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if tasks.Contain(cfg.Log, "a held Battle.net dial", func() {
				if cfg.Admit != nil {
					if err := cfg.Admit(conn); err != nil {
						if n := refusals.Hit(err.Error()); n > 0 {
							cfg.Log.Warnf("[stall] %s refused: %v (x%d)", conn.RemoteAddr(), err, n)
						}
						conn.Close()
						return
					}
				}
				if !take(conn) {
					return
				}
				defer func() {
					mu.Lock()
					delete(held, conn)
					mu.Unlock()
				}()
				if cfg.OnHold != nil {
					cfg.OnHold(true)
					defer cfg.OnHold(false)
				}
				hold(conn, cfg.Log)
			}) {
				conn.Close()
			}
		}()
	}
}

// hold keeps the client's original connection open until it closes.
func hold(conn net.Conn, log logx.Logger) {
	defer conn.Close()
	peer := conn.RemoteAddr()
	log.Infof("[stall] %s connected (held open for the relay)", peer)
	// What the client sends is thrown away.
	_, _ = io.Copy(io.Discard, conn)
	log.Infof("[stall] %s closed", peer)
}

type discard struct{}

func (discard) Infof(string, ...any) {}
func (discard) Warnf(string, ...any) {}
