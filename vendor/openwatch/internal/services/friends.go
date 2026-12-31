// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package services

import (
	"slices"
	"strings"

	"openwatch/internal/accounts"
)

// Outcomes of RequestFriend.
const (
	RequestSent    = "sent"
	RequestAdded   = "added" // they had asked first
	RequestPending = "pending"
	RequestUnknown = "unknown"
	RequestSelf    = "self"
	RequestAlready = "already"
)

// RequestFriend asks the owner of a BattleTag to be friends. It returns the target and the outcome.
func (s *Social) RequestFriend(me *accounts.Account, tag string) (*accounts.Account, string, error) {
	target, err := s.registry.ByBattleTag(tag)
	if err != nil {
		return nil, "", err
	}
	if target == nil {
		return nil, RequestUnknown, nil
	}
	if target.ID == me.ID {
		return target, RequestSelf, nil
	}
	friends, err := s.FriendsOf(me)
	if err != nil {
		return nil, "", err
	}
	for _, f := range friends {
		if f == target {
			return target, RequestAlready, nil
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if target.Virtual {
		return target, RequestAdded, s.acceptLocked(me, target)
	}
	if slices.Contains(target.Profile.FriendRequests, me.Name) {
		return target, RequestPending, nil
	}
	if slices.Contains(me.Profile.FriendRequests, target.Name) {
		// They asked first: a request back means yes.
		return target, RequestAdded, s.acceptLocked(me, target)
	}
	target.Profile.FriendRequests = append(target.Profile.FriendRequests, me.Name)
	return target, RequestSent, target.Save()
}

func withoutName(list []string, name string) []string {
	out := []string{}
	for _, n := range list {
		if !strings.EqualFold(n, name) {
			out = append(out, n)
		}
	}
	return out
}

// AcceptFriend makes two accounts friends and drops the request between them.
func (s *Social) AcceptFriend(me, inviter *accounts.Account) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.acceptLocked(me, inviter)
}

func (s *Social) acceptLocked(me, inviter *accounts.Account) error {
	for _, pair := range [][2]*accounts.Account{{me, inviter}, {inviter, me}} {
		account, other := pair[0], pair[1]
		if account.Virtual {
			continue
		}
		p := account.Profile
		p.FriendRequests = withoutName(p.FriendRequests, other.Name)
		if !slices.Contains(p.Friends, other.Name) {
			p.Friends = append(p.Friends, other.Name)
		}
		if err := account.Save(); err != nil {
			return err
		}
	}
	return nil
}

// DeclineFriend drops a friend request.
func (s *Social) DeclineFriend(me, inviter *accounts.Account) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	me.Profile.FriendRequests = withoutName(me.Profile.FriendRequests, inviter.Name)
	return me.Save()
}

// RemoveFriend ends a friendship in both profiles.
func (s *Social) RemoveFriend(me, friend *accounts.Account) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, pair := range [][2]*accounts.Account{{me, friend}, {friend, me}} {
		account, other := pair[0], pair[1]
		if account.Virtual {
			continue
		}
		account.Profile.Friends = withoutName(account.Profile.Friends, other.Name)
		if err := account.Save(); err != nil {
			return err
		}
	}
	return nil
}
