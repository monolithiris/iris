// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package lobby is the lobby server: the state shared by all sessions, one session per connected client, and
// the loop that accepts connections. A connection's handshake proves it holds the keys of a Battle.net sign-in,
// and the login takes its account from that sign-in. Message handlers live in package handlers and register
// themselves with the Router; the matchmaker and the game server are reached through interfaces defined here.
package lobby

import (
	"fmt"
	"sort"

	"openwatch/internal/jamcodec"
)

// Handler handles one decoded message of a session. It runs under the server's state lock.
type Handler func(s *Session, value jamcodec.Message)

type routeKey struct{ crc, id uint32 }

// Router maps (protocol group, message id) to the function that handles it.
type Router struct {
	handlers map[routeKey]Handler
	fanOut   map[routeKey]bool // the messages whose handlers send to other players' sessions
	bulk     map[routeKey]bool // the messages a client sends in the thousands at once (AddBulk)
}

// NewRouter returns an empty Router.
func NewRouter() *Router {
	return &Router{handlers: map[routeKey]Handler{}, fanOut: map[routeKey]bool{}, bulk: map[routeKey]bool{}}
}

// Add registers a handler. A message that has one already is a bug in the handler tables, so it panics.
func (r *Router) Add(crc uint32, id uint32, h Handler) {
	k := routeKey{crc, id}
	if _, ok := r.handlers[k]; ok {
		panic(fmt.Sprintf("lobby: message %08X/%d already has a handler", crc, id))
	}
	r.handlers[k] = h
}

// AddFanOut registers a handler that sends to other players' sessions: a chat line, an invite, a party's change. Each
// session's requests of such handlers share one bound (Settings.FanOutBurst), and one past it is dropped before its handler
// runs.
func (r *Router) AddFanOut(crc uint32, id uint32, h Handler) {
	r.Add(crc, id, h)
	r.fanOut[routeKey{crc, id}] = true
}

// AddBulk registers a handler of a message the client sends in the thousands at once (the Workshop editor's rule tree: one
// message per rule part, some 2,500 for a 121-rule script, live 2026-11-08). Such a message counts against its own bucket
// (BulkBurst, BulkRate), not the request and fan-out bounds, which a paste would exhaust and close the connection on.
func (r *Router) AddBulk(crc uint32, id uint32, h Handler) {
	r.Add(crc, id, h)
	r.bulk[routeKey{crc, id}] = true
}

// Bulk reports whether a message was registered with AddBulk.
func (r *Router) Bulk(crc, id uint32) bool { return r.bulk[routeKey{crc, id}] }

// FansOut reports whether a message's handler sends to other players' sessions (AddFanOut).
func (r *Router) FansOut(crc, id uint32) bool { return r.fanOut[routeKey{crc, id}] }

// On registers one handler for several message ids of a group.
func (r *Router) On(crc uint32, h Handler, ids ...uint32) {
	for _, id := range ids {
		r.Add(crc, id, h)
	}
}

// Get returns the handler of a message, or nil.
func (r *Router) Get(crc, id uint32) Handler { return r.handlers[routeKey{crc, id}] }

// Len is the number of registered messages.
func (r *Router) Len() int { return len(r.handlers) }

// Registered lists the (group, message id) pairs that have a handler, sorted.
func (r *Router) Registered() [][2]uint32 {
	out := make([][2]uint32, 0, len(r.handlers))
	for k := range r.handlers {
		out = append(out, [2]uint32{k.crc, k.id})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i][0] != out[j][0] {
			return out[i][0] < out[j][0]
		}
		return out[i][1] < out[j][1]
	})
	return out
}
