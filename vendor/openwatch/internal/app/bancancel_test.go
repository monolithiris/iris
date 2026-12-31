// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"context"
	"crypto/rand"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
	"openwatch/internal/bnet"
	"openwatch/internal/bnet/rpc"
	"openwatch/internal/catalog"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/server"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/logx"
	"openwatch/internal/passwords"
	"openwatch/internal/signin"
	"openwatch/internal/srp"
	"openwatch/internal/testutil"
)

// actServer is a server with its lobby, its game server (matches with no game in them) and the admin acts, and Ana and Bob, who have
// passwords and are logged in. capacity is the game server's.
func actServer(t *testing.T, capacity server.Capacity) (srv *Server, ana, bob *lobbytest.Client) {
	t.Helper()
	log := logx.New(io.Discard)
	store, err := passwords.Open(filepath.Join(t.TempDir(), "passwords.json"), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Ana", "Bob"} {
		v, err := srp.NewVerifier(rand.Reader, name, []byte("correct horse"), srp.AbsoluteMinIterations)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.SetVerifier(name, v); err != nil {
			t.Fatal(err)
		}
	}
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	srv = &Server{log: log, security: &security{passwords: store, log: log}, store: signin.New(signin.Config{})}
	srv.game = server.New(server.Config{Host: Loopback, NewMatch: (&servertest.Factory{}).NewMatch, Messages: codec, Log: log, Capacity: capacity})
	if err := srv.game.Start(); err != nil {
		t.Fatal(err)
	}
	maps, err := catalog.LoadGameMaps(lobbytest.FindData(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		srv.mm = matchmaker.New(s.MatchEnv(), maps, nil, matchmaker.Settings{})
		s.Matchmaker, s.Game = srv.mm, srv.game
		handlers.Register(s, srv.mm)
	}, lobby.Settings{})
	srv.lobby = h.Server
	var listeners [2]net.Listener
	for i := range listeners {
		if listeners[i], err = net.Listen("tcp4", net.JoinHostPort(Loopback, "0")); err != nil {
			t.Fatal(err)
		}
	}
	srv.emulator, err = bnet.Start(ctx, bnet.Config{RPC: rpc.Config{
		LobbyPort: 13724, Store: srv.store, Identify: func(rpc.Peer) (string, error) { return "", nil },
		Profile: func(string) (rpc.Profile, error) { return rpc.Profile{}, nil },
	}}, listeners[0], listeners[1])
	if err != nil {
		t.Fatal(err)
	}
	watched := make(chan struct{})
	go func() { defer close(watched); WatchGame(ctx, srv.lobby, srv.mm, srv.game.Events(), log) }()
	t.Cleanup(func() {
		cancel()
		<-watched
		srv.game.Stop()
		_ = srv.emulator.Wait()
	})
	srv.admin = admin.NewServer(admin.Config{})
	srv.registerActs(srv.admin)
	return srv, h.Login("Ana"), h.Login("Bob")
}

// A ban, a suspension and a test ban cancel the match the account plays in before they end its play, whoever asks for the act: the
// other players are told of the cheater (36313) and sent home. A kick and a silence cancel nothing, and an account in no match is
// banned as before. Catches: a ban that lets the match go on, and a deadlock on the state lock.
func TestABanCancelsTheMatchTheAccountPlaysIn(t *testing.T) {
	const cancelled = "its match is cancelled; "
	for _, c := range []struct {
		act     string
		args    map[string]string
		playing bool
		cancels bool
	}{
		{"account.ban", map[string]string{"name": "Ana", "reason": "aim bot"}, true, true},
		{"account.suspend", map[string]string{"name": "Ana", "until": "7d"}, true, true},
		{"account.testban", map[string]string{"name": "Ana"}, true, true},
		{"account.kick", map[string]string{"name": "Ana"}, true, false},
		{"account.silence", map[string]string{"name": "Ana", "until": "1d"}, true, false},
		{"account.ban", map[string]string{"name": "Ana"}, false, false},
	} {
		t.Run(c.act, func(t *testing.T) {
			srv, _, bob := actServer(t, server.Capacity{})
			ctx := context.Background()
			players := []gamehost.PlayerSpec{{Account: accounts.ID("Bob"), Name: "Bob", Team: 1}}
			if c.playing {
				players = append(players, gamehost.PlayerSpec{Account: accounts.ID("Ana"), Name: "Ana"})
			}
			if _, err := srv.game.CreateMatch(ctx, gamehost.MapSpec{TeamSizes: [2]int{1, 1}}, players, 7); err != nil {
				t.Fatal(err)
			}
			bob.Flush()
			reply := srv.admin.Do(ctx, "test", c.act, c.args)
			if !reply.OK {
				t.Fatal(reply.Error)
			}
			if strings.Contains(string(reply.Result), cancelled) != c.cancels {
				t.Errorf("the reply is %s, want the match cancelled: %v", reply.Result, c.cancels)
			}
			var told []uint64
			for _, m := range bob.Collect(500 * time.Millisecond) {
				if m.CRC == jamgroups.Ranked && m.ID == 36313 {
					told = append(told, jamcodec.UintAt(jamcodec.MessageAt(m.Value, "+0x78"), "+0x0"))
				}
			}
			if c.cancels != (len(told) == 1 && told[0] == accounts.ID("Ana")) || !c.cancels && len(told) != 0 {
				t.Errorf("Bob is told of the cheaters %X", told)
			}
			if in, err := srv.game.PlayerOf(ctx, accounts.ID("Bob")); err != nil || (in == nil) != c.cancels {
				t.Errorf("Bob's seat after the act: %+v %v", in, err)
			}
			if kicked := strings.Contains(string(reply.Result), "the lobby session ended"); kicked != (c.act != "account.silence") {
				t.Errorf("the reply is %s, Ana kicked: %v", reply.Result, kicked)
			}
		})
	}
}

// A chat admin lifts a ban, a suspension and a silence, each with its own act. Catches: an account that stays shut out, and an
// act that lifts a sanction of the other kind.
func TestAChatAdminLiftsASanction(t *testing.T) {
	srv, _, _ := actServer(t, server.Capacity{})
	srv.lobby.LockState()
	ana, errAna := srv.lobby.Accounts.Get("Ana")
	bob, errBob := srv.lobby.Accounts.Get("Bob")
	srv.lobby.UnlockState()
	if errAna != nil || errBob != nil {
		t.Fatal(errAna, errBob)
	}
	for _, c := range []struct {
		act       string
		args      map[string]string
		out, mute bool
	}{
		{"account.ban", map[string]string{"reason": "aim bot"}, true, false},
		{"account.unsuspend", map[string]string{}, true, false},
		{"account.unban", map[string]string{}, false, false},
		{"account.suspend", map[string]string{"until": "7d"}, true, false},
		{"account.unban", map[string]string{}, true, false},
		{"account.unsuspend", map[string]string{}, false, false},
		{"account.silence", map[string]string{"until": "permanent"}, false, true},
		{"account.unsilence", map[string]string{}, false, false},
	} {
		c.args["name"] = "Ana"
		if err := srv.chatAct(bob, c.act, c.args); err != nil {
			t.Fatalf("%s: %v", c.act, err)
		}
		_, out := srv.security.passwords.Sanction("Ana", time.Now())
		srv.lobby.LockState()
		mute := ana.Profile.SilencedUntil != 0
		srv.lobby.UnlockState()
		if out != c.out || mute != c.mute {
			t.Errorf("after %s: shut out %v, silenced %v; want %v, %v", c.act, out, mute, c.out, c.mute)
		}
	}
}

// A chat admin's rename changes the name a player shows, not the account's, and gives a player who shows the name already another
// one; a border is the one of the level asked for, with the player's level kept. Each client gets its new card (20502). Catches:
// two players with one name, a sign-in name that changes, and a border that takes the level along.
func TestAChatAdminChangesAPlayersCard(t *testing.T) {
	srv, ana, _ := actServer(t, server.Capacity{})
	srv.lobby.LockState()
	a, errAna := srv.lobby.Accounts.Get("Ana")
	b, errBob := srv.lobby.Accounts.Get("Bob")
	srv.lobby.UnlockState()
	if errAna != nil || errBob != nil {
		t.Fatal(errAna, errBob)
	}
	card := func() (tag string, frame, level uint64) {
		t.Helper()
		for _, m := range ana.Collect(500 * time.Millisecond) {
			if m.CRC == jamgroups.InConnect && m.ID == 20502 {
				record := jamcodec.MessageAt(m.Value, "+0x78")
				tag, frame, level = jamcodec.StringAt(record, "+0x40"), jamcodec.UintAt(record, "+0x28"), jamcodec.UintAt(record, "+0x38")
			}
		}
		return tag, frame, level
	}
	act := func(act string, args map[string]string) {
		t.Helper()
		if err := srv.chatAct(b, act, args); err != nil {
			t.Fatalf("%s %v: %v", act, args, err)
		}
	}
	ana.Flush()
	act("account.rename", map[string]string{"name": "Ana", "to": "Whatever"})
	if tag, _, _ := card(); tag != accounts.BattleTag("Whatever", a.ID) || a.Name != "Ana" {
		t.Errorf("Ana's card says %q and the account is %q", tag, a.Name)
	}
	act("account.rename", map[string]string{"name": "Bob", "to": "whatever"}) // the name is Ana's now, in another letter case
	if tag, _, _ := card(); b.Profile.PlayerName != "whatever" || tag != accounts.BattleTag("whatever2", a.ID) {
		t.Errorf("Bob shows %q and Ana's card says %q", b.Profile.PlayerName, tag)
	}
	if err := srv.chatAct(b, "account.rename", map[string]string{"name": "Ana", "to": "no name"}); err == nil {
		t.Error("a name with a space was taken")
	}
	if err := srv.chatAct(b, "account.rename", map[string]string{"name": "Ana", "to": "FagKiller99"}); err == nil {
		t.Error("a name with a slur was taken")
	}
	level := a.Profile.Level
	own := srv.lobby.Content.Collection.PortraitFrame(a.Profile)
	act("account.border", map[string]string{"name": "Ana", "level": "2991"})
	if _, frame, shown := card(); frame != srv.lobby.Content.Collection.Border(2991) || frame == own || shown != uint64(level) {
		t.Errorf("the card has the border %X at level %d, want %X at %d", frame, shown, srv.lobby.Content.Collection.Border(2991), level)
	}
	act("account.border", map[string]string{"name": "Ana", "level": "off"})
	if _, frame, _ := card(); frame != own {
		t.Errorf("the card has the border %X, want its level's %X", frame, own)
	}
}
