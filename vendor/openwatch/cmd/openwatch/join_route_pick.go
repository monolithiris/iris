// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"openwatch/internal/gameroute"
	"openwatch/internal/logx"
	"openwatch/internal/signon"
)

// routeSockets is how many sockets a join times to the game server, routesKept how many it keeps (the game's and its
// spares), routePickTime how long the pick may take (about 2 s).
const (
	routeSockets  = 8
	routesKept    = 3
	routePickTime = 5 * time.Second
	loopbackTime  = 3 * time.Second // each try of the loopback request (loopbackGame)
)

// routePick is a join's chosen route: the game sends to local (127.0.0.1 at the game server's port), and the bridge
// carries its datagrams to server through routes, the best of the sockets timed first.
type routePick struct {
	local  gameroute.Conn
	routes []gameroute.Conn
	server netip.AddrPort
	report signon.RouteReport // what the pick measured, for the server's log
}

// pickRoute times routeSockets sockets to the welcome's game server and, when the server answers and agrees to name
// the game server at loopback for this session, returns the fastest with the loopback socket the game will send to. It
// returns nil, the game then going to the server itself, when the server is on loopback already, answers no probe, or
// its game port is taken here (a server on this PC).
func pickRoute(ctx context.Context, session *signon.Session, log logx.Logger, notice joinNotice) *routePick {
	game, err := netip.ParseAddrPort(session.Welcome.Game)
	if err != nil || game.Addr().IsLoopback() {
		return nil
	}
	// A game server on this PC holds the port on some address; a bridge on loopback could take its datagrams.
	held, err := gameroute.Listen(netip.AddrPortFrom(netip.IPv4Unspecified(), game.Port()))
	if err != nil {
		notice.note(routePortBusy)
		log.Infof("[route] The game goes to the server itself: UDP %d is taken here (%v).", game.Port(), err)
		return nil
	}
	held.Close()
	local, err := gameroute.Listen(netip.AddrPortFrom(netip.MustParseAddr(signon.LoopbackGameHost), game.Port()))
	if err != nil {
		notice.note(routePortBusy)
		log.Infof("[route] The game goes to the server itself: UDP %d is taken here (%v).", game.Port(), err)
		return nil
	}
	pickCtx, cancel := context.WithTimeout(ctx, routePickTime)
	defer cancel()
	routes, times, err := gameroute.Choose(pickCtx, game, routeSockets, routesKept)
	if err != nil {
		local.Close()
		if errors.Is(err, gameroute.ErrNoAnswer) {
			notice.note(routeNoReply)
		}
		log.Infof("[route] The game goes to the server itself: %v.", err)
		return nil
	}
	report := reportOf(times)
	if err := loopbackGame(ctx, func(ctx context.Context) error { return session.LoopbackGame(ctx, report) }); err != nil {
		local.Close()
		for _, c := range routes {
			c.Close()
		}
		log.Infof("[route] The game goes to the server itself: %v.", err)
		return nil
	}
	log.Infof("[route] The game goes through the best of %d routes to %s: %s.", len(times), game, describeTimes(times))
	return &routePick{local: local, routes: routes, server: game, report: report}
}

// loopbackGame asks the server (ask: a Session's LoopbackGame) to name the game server at loopback in the session's matches,
// a second time when the first try ends with no answer: the server names loopback before it answers, so a lost answer would
// leave the session on loopback while the launcher sends the game to the server itself. The request may come twice (the server
// only sets the host again). Each try has its own time, not what is left of the pick's.
func loopbackGame(ctx context.Context, ask func(context.Context) error) error {
	var err error
	for range 2 {
		tryCtx, cancel := context.WithTimeout(ctx, loopbackTime)
		err = ask(tryCtx)
		cancel()
		if err == nil || errors.Is(err, signon.ErrNoLoopbackGame) || ctx.Err() != nil {
			return err
		}
	}
	return err
}

// reportOf is what the pick measured, for the server's log: times[0] is the picked route's.
func reportOf(times []gameroute.Times) signon.RouteReport {
	tenths := func(d time.Duration) uint16 { return uint16(min(d/(100*time.Microsecond), 65535)) }
	medians := make([]time.Duration, 0, len(times))
	for _, t := range times {
		if len(t.Answers) > 0 {
			medians = append(medians, t.Median())
		}
	}
	slices.Sort(medians)
	r := signon.RouteReport{Routes: uint8(min(len(times), 255))}
	if len(medians) > 0 {
		r.Middle, r.Slowest = tenths(medians[len(medians)/2]), tenths(medians[len(medians)-1])
	}
	if len(times) > 0 {
		r.Median, r.P90 = tenths(times[0].Median()), tenths(times[0].P90())
		r.LossPercent = uint8(times[0].Loss()*100 + 0.5)
	}
	return r
}

// describeTimes is each socket's median round trip and loss, for the log.
func describeTimes(times []gameroute.Times) string {
	parts := make([]string, len(times))
	for i, t := range times {
		parts[i] = fmt.Sprintf("%.1f ms/%d%%", float64(t.Median().Microseconds())/1000, int(t.Loss()*100+0.5))
	}
	return strings.Join(parts, ", ")
}
