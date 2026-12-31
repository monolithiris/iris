// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package voiceserver

// Each account's voice sender id. A Vivox client derives its sender id from its account (a client's id is the same
// in every call and every login; Unity's library would not show a talker whose frames came under another id,
// 2026-11-08), and the roster tells the others which account an id is. The hash is not known, so the server cannot
// compute the id itself; instead it binds each account to the id it uses and refuses that id to every other account
// while the binding holds: while the account has a call with it, and for idGrace after the account last used it. A
// binding nobody holds frees itself, so that an account that took another's id first cannot keep that player out of
// voice. The bindings are kept in memory only: after a restart every account takes its id again with its first frame.

import "time"

// idGrace is how long an account's sender id stays its own after its last frame, with no call.
const idGrace = 10 * time.Minute

// idsSwept is how many bindings are kept before the ones that no longer hold are dropped.
const idsSwept = 4096

type senderIDs struct {
	byUser map[string]*binding
	byID   map[uint32]string
}

type binding struct {
	id   uint32
	last time.Time // the account's last frame under the id
	// other: the id came from an address that is not the player's (leg.tunnelled), so the player's own address may bring another.
	other bool
}

func newSenderIDs() *senderIDs {
	return &senderIDs{byUser: map[string]*binding{}, byID: map[uint32]string{}}
}

// holds reports whether user's binding still holds at now; live reports whether an account has a call with its id.
func (s *senderIDs) holds(user string, now time.Time, live func(string) bool) bool {
	b := s.byUser[user]
	return b != nil && (live(user) || now.Sub(b.last) < idGrace)
}

// holder is the account id is bound to at now, "" for none.
func (s *senderIDs) holder(id uint32, now time.Time, live func(string) bool) string {
	if u, ok := s.byID[id]; ok && s.holds(u, now, live) {
		return u
	}
	return ""
}

// bind gives id to user at now (route found that it may): user's former id and id's former holder are let go.
func (s *senderIDs) bind(user string, id uint32, now time.Time, live func(string) bool) {
	if len(s.byUser) >= idsSwept {
		for u := range s.byUser {
			if !s.holds(u, now, live) {
				s.drop(u)
			}
		}
	}
	if other, ok := s.byID[id]; ok && other != user {
		s.drop(other)
	}
	if b := s.byUser[user]; b != nil && b.id != id {
		s.drop(user)
	}
	s.byUser[user] = &binding{id: id, last: now}
	s.byID[id] = user
}

// used marks user's id as used at now.
func (s *senderIDs) used(user string, now time.Time) {
	if b := s.byUser[user]; b != nil {
		b.last = now
	}
}

func (s *senderIDs) drop(user string) {
	if b := s.byUser[user]; b != nil {
		delete(s.byID, b.id)
		delete(s.byUser, user)
	}
}
