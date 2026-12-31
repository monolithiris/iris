// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/signon"
)

// registerCardActs registers the acts that change what a player's card shows: its name and its border.
func (srv *Server) registerCardActs(a *admin.Server) {
	a.HandleAudited("account.rename", forAccount(func(name string, args map[string]string) (any, error) {
		to := strings.TrimSpace(args["to"])
		if err := accounts.ValidNewName(to); err != nil {
			return nil, err
		}
		if handlers.BadName(srv.lobby, to) {
			return nil, signon.ErrNameNotAllowed
		}
		return srv.rename(name, to)
	}), "name", "to")
	a.HandleAudited("account.border", forAccount(func(name string, args map[string]string) (any, error) {
		var frame uint64
		if args["level"] != "off" {
			level, err := strconv.Atoi(args["level"])
			if err != nil || level < 1 || level > accounts.MaxLevel {
				return nil, fmt.Errorf("the level is %q, not 1 to %d or off", args["level"], accounts.MaxLevel)
			}
			frame = srv.lobby.Content.Collection.Border(level)
		}
		srv.lobby.LockState()
		defer srv.lobby.UnlockState()
		if err := srv.checkKnown(name); err != nil {
			return nil, err
		}
		account, err := srv.lobby.Accounts.Get(name)
		if err != nil {
			return nil, err
		}
		return "the border is set", srv.changeCard(account, func(p *accounts.Profile) { p.FrameGUID = accounts.GUID(frame) })
	}), "name", "level")
}

// chatAct runs an act for the admin whose chat command asks for it, an account act on the account as its password record spells it.
func (srv *Server) chatAct(by *accounts.Account, act string, args map[string]string) error {
	if spelled := srv.security.passwords.Spellings(args["name"]); len(spelled) > 0 && !slices.Contains(spelled, args["name"]) {
		args["name"] = spelled[0]
	}
	if reply := srv.admin.Do(srv.lobby.Context(), "chat admin "+by.Name, act, args); !reply.OK {
		return errors.New(strings.TrimPrefix(reply.Error, "passwords: "))
	}
	return nil
}

// rename gives an account's player a name to show, the part of its BattleTag before the '#'. A player who shows it already gets another
// one (accounts.Registry.FreeName). The account's own name, which signs it in, stays.
func (srv *Server) rename(name, to string) (string, error) {
	srv.lobby.LockState()
	defer srv.lobby.UnlockState()
	if err := srv.checkKnown(name); err != nil {
		return "", err
	}
	account, err := srv.lobby.Accounts.Get(name)
	if err != nil {
		return "", err
	}
	holder, err := srv.lobby.Accounts.Shown(to, account.ID)
	if err != nil {
		return "", err
	}
	said := ""
	if holder != nil {
		other, err := srv.lobby.Accounts.FreeName(to)
		if err != nil {
			return "", err
		}
		if err := srv.changeCard(holder, func(p *accounts.Profile) { p.PlayerName = other }); err != nil {
			return "", err
		}
		said = "; " + holder.Name + ", who had the name, is now " + holder.BattleTag()
	}
	if err := srv.changeCard(account, func(p *accounts.Profile) { p.PlayerName = to }); err != nil {
		return "", err
	}
	return account.Name + " is now " + account.BattleTag() + said, nil
}

// changeCard changes what a player's card shows, keeps it and shows the card again. The caller holds the state lock.
func (srv *Server) changeCard(account *accounts.Account, change func(p *accounts.Profile)) error {
	work := account.Profile.Clone()
	change(work)
	if err := keepProfile(account, work); err != nil {
		return err
	}
	srv.lobby.PushProfile(account, nil)
	handlers.CardChanged(srv.lobby, account)
	if sess := srv.lobby.SessionOf(account.ID); sess != nil && sess.LoggedIn() {
		sess.SendAll(sess.OwnCard()) // the name its own chat lines have
	}
	return nil
}
