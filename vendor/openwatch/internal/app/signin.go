// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
	"openwatch/internal/bnet/rpc"
	"openwatch/internal/content"
	"openwatch/internal/lobby"
	"openwatch/internal/logx"
	"openwatch/internal/signin"
)

// rpcConfig is the login RPC of the server: it takes connections only from the games it serves, signs each in
// as its game's account into the store the lobby's handshake and login read, and refers the game to the lobby. It
// keeps a signed-in stream open for as long as the game does (D32).
//
// patched says of a connection whether its game has the change of the add-on whose events the server offers.
func rpcConfig(games Games, lobbyAddr netip.AddrPort, store *signin.Store, l *lobby.Server, patched func(rpc.Peer) bool, log logx.Logger) rpc.Config {
	return rpc.Config{
		LobbyPort: int(lobbyAddr.Port()),
		Store:     store,
		Admit:     admit(games),
		Identify:  identify(games),
		Patched:   patched,
		Profile:   profile(l),
		Log:       log,
	}
}

// Games names the account of the game at the other end of a loopback connection. A connection whose other end is
// not a game the server serves gets an error naming the program there; the server's loopback listeners close such a
// connection before they read from it, and the Battle.net sign-in refuses it.
type Games interface {
	Account(conn net.Conn) (string, error)
}

// gamesOf is the Games of a resolved configuration: its own, else the server's games on this PC (D40).
func gamesOf(cfg Config) Games {
	if cfg.Games != nil {
		return cfg.Games
	}
	return newLocalGames(cfg.Game, cfg.Account)
}

// identify signs a Battle.net connection in as the account of the game at its other end; nothing the connection
// sends is taken.
func identify(games Games) func(rpc.Peer) (string, error) {
	return func(p rpc.Peer) (string, error) {
		if p.Conn == nil {
			return "", errors.New("no connection to find the program of")
		}
		return games.Account(p.Conn)
	}
}

// admit lets a loopback connection through only when its other end is a game the server serves: for the server's own
// games, a process of the game, whichever account it plays and whether or not its launcher registered it.
func admit(games Games) func(net.Conn) error {
	if g, ok := games.(interface{ Admit(net.Conn) error }); ok {
		return g.Admit
	}
	return func(conn net.Conn) error {
		_, err := games.Account(conn)
		return err
	}
}

// registeredOf is the account registered for the game at the other end of a connection, which the lobby holds its
// login to; nil when the configuration fixed the games.
func registeredOf(games Games) func(net.Conn) (string, bool) {
	if g, ok := games.(interface{ Registered(net.Conn) (string, bool) }); ok {
		return g.Registered
	}
	return nil
}

// profile is an account's Battle.net identity: its id, the game account id the lobby's presence uses, and its
// BattleTag. The profile is read under the lobby's state lock, as the lobby's handlers change it under that lock.
func profile(l *lobby.Server) func(string) (rpc.Profile, error) {
	return func(name string) (rpc.Profile, error) {
		l.LockState()
		defer l.UnlockState()
		a, err := l.Accounts.Get(name)
		if err != nil {
			return rpc.Profile{}, err
		}
		id := accounts.ID(name)
		return rpc.Profile{AccountID: id, GameAccountID: id ^ content.ProAccountBits, BattleTag: a.BattleTag()}, nil
	}
}

// loginReply is the reply of login and login.set: the login limit and how many accounts are signed in and wait.
type loginReply struct {
	Limit    int    `json:"limit"`
	SignedIn int    `json:"signed_in"`
	Waiting  int    `json:"waiting"`
	Message  string `json:"message"`
}

func (srv *Server) loginReply() loginReply {
	limit := srv.logins.Limit()
	in, waiting := srv.logins.Counts()
	text := "no limit on the accounts signed in at once"
	if limit > 0 {
		text = fmt.Sprintf("at most %d accounts signed in at once", limit)
	}
	return loginReply{Limit: limit, SignedIn: in, Waiting: waiting,
		Message: fmt.Sprintf("%s; %d signed in, %d waiting in the login queue", text, in, waiting)}
}

// registerLoginActs registers the acts of the login limit both login RPCs share.
func (srv *Server) registerLoginActs(a *admin.Server) {
	a.Handle("login", func(map[string]string) (any, error) { return srv.loginReply(), nil })
	a.HandleAudited("login.set", func(args map[string]string) (any, error) {
		limit, err := strconv.Atoi(strings.TrimSpace(args["limit"]))
		if err != nil || limit < 0 {
			return nil, fmt.Errorf("limit is %q, not a number 0 or more", args["limit"])
		}
		srv.logins.SetLimit(limit)
		if err := srv.kept.setLoginLimit(limit); err != nil {
			return nil, fmt.Errorf("set, but not kept for the next start: %w", err)
		}
		return srv.loginReply(), nil
	}, "limit")
}
