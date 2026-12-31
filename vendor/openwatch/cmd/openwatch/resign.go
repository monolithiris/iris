// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"context"
	"errors"
	"net"
	"sync"

	"openwatch/internal/logx"
	"openwatch/internal/signon"
)

// resigning signs in again once when the server refuses a channel of a session it no longer knows (D45).
type resigning struct {
	again func(ctx context.Context) (*signon.Session, error)
	log   logx.Logger

	mu  sync.Mutex
	cur *signon.Session
}

func newResigning(session *signon.Session, again func(ctx context.Context) (*signon.Session, error), log logx.Logger) *resigning {
	return &resigning{cur: session, again: again, log: log}
}

func (r *resigning) session() *signon.Session {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cur
}

func (r *resigning) Channel(ctx context.Context) (net.Conn, error) {
	used := r.session()
	conn, err := used.Channel(ctx)
	if !errors.Is(err, signon.ErrChannelRefused) || r.again == nil {
		return conn, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cur != used { // another stream signed in again
		return r.cur.Channel(ctx)
	}
	fresh, signErr := r.again(ctx)
	if signErr != nil {
		r.log.Warnf("[join] The server no longer knows this launcher's sign-in, and signing in again failed: %v", signErr)
		return nil, err
	}
	r.cur = fresh
	r.log.Infof("[join] Signed in again: the server no longer knew this launcher's sign-in")
	return fresh.Channel(ctx)
}
