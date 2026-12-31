// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package bnet runs the login service: the stall that holds the dial the client makes to its
// --BNetServer address (port 1119 by default), and the RPC server on the port the relay in the game pipes the
// plaintext stream to (21119 by default). It listens only where its caller's listeners are.
package bnet

import (
	"context"
	"errors"
	"net"
	"sync"

	"openwatch/internal/bnet/rpc"
	"openwatch/internal/bnet/stall"
	"openwatch/internal/logx"
	"openwatch/internal/tasks"
)

// The ports the client and the relay use.
const (
	StallPort = 1119
	RPCPort   = 21119
)

// Config is how to run the emulator.
type Config struct {
	Stall stall.Config
	RPC   rpc.Config
}

// Emulator is a running emulator.
type Emulator struct {
	rpc  *rpc.Server
	log  logx.Logger
	wg   sync.WaitGroup
	mu   sync.Mutex
	errs []error
}

// Start checks the configuration, then serves the stall on stallListener and the RPC on rpcListener in the
// background until ctx ends.
func Start(ctx context.Context, cfg Config, stallListener, rpcListener net.Listener) (*Emulator, error) {
	server, err := rpc.New(cfg.RPC)
	if err != nil {
		return nil, err
	}
	e := &Emulator{rpc: server, log: cfg.RPC.Log}
	if e.log == nil {
		e.log = cfg.Stall.Log
	}
	e.run("the login stall", func() error { return stall.Serve(ctx, stallListener, cfg.Stall) })
	e.run("the login RPC", func() error { return server.Serve(ctx, rpcListener) })
	return e, nil
}

// run serves on its own goroutine. A panic in serve is logged and ends that server, with the panic among the errors
// Wait returns; the other server goes on.
func (e *Emulator) run(name string, serve func() error) {
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		if err := tasks.Run(e.log, name, serve); err != nil {
			e.mu.Lock()
			e.errs = append(e.errs, err)
			e.mu.Unlock()
		}
	}()
}

// RPC is the emulator's RPC server.
func (e *Emulator) RPC() *rpc.Server { return e.rpc }

// Wait returns when both servers have stopped, with the errors that stopped them other than the end of the
// context.
func (e *Emulator) Wait() error {
	e.wg.Wait()
	e.mu.Lock()
	defer e.mu.Unlock()
	return errors.Join(e.errs...)
}
