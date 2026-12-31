// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
	"openwatch/internal/content"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/tasks"
)

// levelRest is how many times as long as an account took the level.all act rests before the next one, so that the disk and the
// locks a player waits for stay free most of the time.
const levelRest = 4

// registerLevelActs registers the act that sets the level of every account. It returns at once and works in the background, as no
// other act runs before one returns (admin.Server.Do).
func (srv *Server) registerLevelActs(a *admin.Server) {
	a.HandleAudited("level.all", func(args map[string]string) (any, error) {
		level, err := strconv.Atoi(args["level"])
		if err != nil || level < 1 || level > accounts.MaxLevel {
			return nil, fmt.Errorf("the level is %q, not 1 to %d", args["level"], accounts.MaxLevel)
		}
		if !srv.levelling.CompareAndSwap(false, true) {
			return nil, errors.New("the level of every account is being set already")
		}
		// The template first: an account made while the others are set starts at the level too.
		if err := srv.lobby.Accounts.SetTemplateLevel(level); err != nil {
			srv.levelling.Store(false)
			return nil, err
		}
		names := srv.accountsConnectedFirst()
		go tasks.Contain(srv.log, "the level of every account", func() {
			defer srv.levelling.Store(false)
			srv.setLevels(names, level)
		})
		return fmt.Sprintf("the level of %d accounts is being set to %d; new accounts start at it", len(names), level), nil
	}, "level")
}

// setLevels sets the level of the accounts, one after the other, and tells the admins online how it ended. An account that fails keeps
// its level; the others go on.
func (srv *Server) setLevels(names []string, level int) {
	ctx, start, failed := srv.lobby.Context(), time.Now(), 0
	for i, name := range names {
		began := time.Now()
		if err := srv.setLevel(name, level); err != nil {
			failed++
			srv.log.Warnf("The level of %q was not set: %v", name, err)
		}
		select {
		case <-ctx.Done():
			srv.log.Warnf("The server stops: the level of %d of %d accounts was set to %d", i+1-failed, len(names), level)
			return
		case <-time.After(levelRest * time.Since(began)):
		}
	}
	text := fmt.Sprintf("%d accounts are at level %d now.", len(names)-failed, level)
	if failed > 0 {
		text += fmt.Sprintf(" %d were not set; the server's log says why.", failed)
	}
	srv.log.Infof("%s It took %v.", text, time.Since(start).Round(time.Second))
	srv.lobby.LockState()
	defer srv.lobby.UnlockState()
	for _, sess := range srv.lobby.Sessions() {
		if account := sess.Account(); account != nil && srv.lobby.ChatCommands != nil && srv.lobby.ChatCommands(account) {
			srv.lobby.Tell(account.ID, text)
		}
	}
}

// setLevel puts an account at the start of a level. An account nobody has open is changed in its file alone; the file of an open one
// is written after the lobby's state lock is let go.
func (srv *Server) setLevel(name string, level int) error {
	change := func(p *accounts.Profile) bool { return p.SetLevel(level) }
	if open, err := srv.lobby.Accounts.ChangeClosed(name, change); !open {
		return err
	}
	account, err := func() (*accounts.Account, error) {
		srv.lobby.LockState()
		defer srv.lobby.UnlockState()
		account, err := srv.lobby.Accounts.Get(name)
		if err != nil || !change(account.Profile) {
			return account, err
		}
		if sess := srv.lobby.SessionOf(account.ID); sess != nil && sess.LoggedIn() {
			sess.Send(jamgroups.ProgressionIn, 24313, content.Message{"+0x78": level, "+0x80": 0})
		}
		handlers.CardChanged(srv.lobby, account)
		return account, account.SaveLater(func(err error) { srv.log.Warnf("The level of %q was not saved: %v", name, err) })
	}()
	if err != nil {
		return err
	}
	account.WriteLater()
	return nil
}
