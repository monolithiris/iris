// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"os"
	"strconv"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/app"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/fakeclient"
	"openwatch/internal/game/messages"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/logx"
	"openwatch/internal/passwords"
	"openwatch/internal/paths"
	"openwatch/internal/signon"
	"openwatch/internal/srp"
)

func TestFriendBotOnlyAcceptsItsTester(t *testing.T) {
	request := jamcodec.Message{"+0x30": "Viewer#1234", "+0x0": jamcodec.ID16(42)}
	if id := friendBotInviter(request, "viewer#1234"); jamcodec.UintAt(id, "+0x0") != 42 {
		t.Fatal("the designated tester's request was rejected")
	}
	if id := friendBotInviter(request, "Viewer#5678"); id != nil {
		t.Fatal("a different player's request was accepted")
	}
}

type friendBotTestPeers struct{}

func (friendBotTestPeers) Account(net.Conn) (string, error) {
	return "", errors.New("use the test accounts' password sign-in")
}

func (friendBotTestPeers) Admit(net.Conn) error { return nil }

func TestFriendBotLiveJoinAndSpectate(t *testing.T) {
	game := os.Getenv("OPENWATCH_FRIEND_BOT_GAME")
	if game == "" {
		t.Skip("set OPENWATCH_FRIEND_BOT_GAME to the game client executable")
	}
	root, err := paths.FindRoot()
	if err != nil {
		t.Fatal(err)
	}
	cfg := app.DefaultConfig()
	cfg.Hosting, cfg.Bind, cfg.SourceURL = true, app.Loopback, "http://localhost/source"
	cfg.Game, cfg.Account, cfg.Games = game, "Viewer", friendBotTestPeers{}
	cfg.StallPort, cfg.RPCPort, cfg.LobbyPort, cfg.ReplayPort, cfg.IngestPort = 0, 0, 0, 0, 0
	cfg.SignOnPort = friendBotTestPort(t, "tcp")
	cfg.GamePort = friendBotTestPort(t, "udp")
	signInAddr := net.JoinHostPort(cfg.Bind, strconv.Itoa(cfg.SignOnPort))
	repo := paths.New(root)
	p := paths.New(t.TempDir())
	p.Data, p.Cache, p.BnetDescriptors, p.Template = repo.Data, repo.Cache, repo.BnetDescriptors, repo.Template
	if err := os.MkdirAll(p.Local, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := passwords.Open(p.Passwords, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw := make([]byte, 24)
	rand.Read(raw)
	password := hex.AppendEncode(nil, raw)
	clear(raw)
	defer clear(password)
	for _, name := range []string{"FriendBot", "Viewer"} {
		v, err := srp.NewVerifier(rand.Reader, name, password, srp.DefaultIterations)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.SetVerifier(name, v); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	var serverLog bytes.Buffer
	server, err := app.Start(ctx, cfg, p, logx.New(&serverLog))
	if err != nil {
		cancel()
		t.Log(serverLog.String())
		t.Fatal(err)
	}
	defer func() {
		cancel()
		if err := server.Wait(); err != nil {
			t.Error(err)
		}
		if t.Failed() {
			t.Log(serverLog.String())
		}
	}()

	botTag := accounts.BattleTag("FriendBot", accounts.ID("FriendBot"))
	viewerTag := accounts.BattleTag("Viewer", accounts.ID("Viewer"))
	botIn, commands := io.Pipe()
	botDone := make(chan error, 1)
	botPassword := append([]byte(nil), password...)
	go func() {
		botDone <- playFriendBot(ctx, signInAddr, "FriendBot", viewerTag, botPassword, botIn, io.Discard)
	}()
	defer func() {
		cancel()
		commands.Close()
		botIn.Close()
		if err := <-botDone; err != nil && err != context.Canceled {
			t.Error(err)
		}
	}()
	client := friendBotTestViewer(t, ctx, signInAddr, repo.Data, password)
	if err := client.Send(jamgroups.FriendsOut, 27000, jamcodec.Message{"+0x78": 1, "+0x80": 1, "+0x88": botTag}); err != nil {
		t.Fatal(err)
	}
	friendBotTestPacket(t, client, jamgroups.Friends, 27105)
	if _, err := io.WriteString(commands, "group\n"); err != nil {
		t.Fatal(err)
	}
	invite := friendBotTestPacket(t, client, jamgroups.Party, 20704)
	if err := client.Send(jamgroups.PartyOut, 22108, jamcodec.Message{"+0x78": jamcodec.MessageAt(invite, "+0x78")}); err != nil {
		t.Fatal(err)
	}
	friendBotTestActivity(t, client, content.PresenceInGroup)
	if err := client.Send(jamgroups.PartyOut, 22107, jamcodec.Message{}); err != nil {
		t.Fatal(err)
	}
	friendBotTestActivity(t, client, content.PresenceInMenus)
	if _, err := io.WriteString(commands, "custom\n"); err != nil {
		t.Fatal(err)
	}
	friendBotTestActivity(t, client, content.PresenceCustomLobby)
	friendBotTestActivity(t, client, content.PresenceCustomMatch)
	meta := friendBotTestPacket(t, client, jamgroups.PlatformFriends, 31801)
	entries := jamcodec.ListAt(meta, "+0x78")
	if len(entries) != 1 {
		t.Fatalf("friend matches = %d, want the bot's room", len(entries))
	}
	desc := jamcodec.MessageAt(entries[0].(jamcodec.Message), "+0x0")
	room := jamcodec.MessageAt(desc, "+0x18")
	codec, err := messages.Load(repo.Data)
	if err != nil {
		t.Fatal(err)
	}

	heroes, err := catalog.LoadGameHeroes(repo.Data)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []int{0, 2} {
		if err := client.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{
			"+0x78": room, "+0x88": jamcodec.MessageAt(desc, "+0x28"),
			"+0x98": jamcodec.UintAt(desc, "+0x54"), "+0x99": action, "+0xA0": int64(-1),
		}); err != nil {
			t.Fatal(err)
		}
		handoff := friendBotTestPacket(t, client, jamgroups.Handoff, 20600)
		stop, err := startFriendBotGame(ctx, handoff, codec, heroes.Fallback().GUID)
		if err != nil {
			t.Fatalf("action %d did not connect to the game: %v", action, err)
		}
		stop()
		if err := client.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{"+0x78": room}); err != nil {
			t.Fatal(err)
		}
		friendBotTestPacket(t, client, jamgroups.MatchLobby, 53003)
		t.Logf("action %d connected to the bot's live game", action)
	}
}

func friendBotTestPort(t *testing.T, network string) int {
	t.Helper()
	if network == "udp" {
		listener, err := net.ListenPacket("udp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		return listener.LocalAddr().(*net.UDPAddr).Port
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func friendBotTestViewer(t *testing.T, ctx context.Context, address, data string, password []byte) *fakeclient.Client {
	t.Helper()
	schemas, err := fakeclient.LoadSchemas(data)
	if err != nil {
		t.Fatal(err)
	}
	session, err := signon.SignIn(ctx, address, "Viewer", password)
	if err != nil {
		t.Fatal(err)
	}
	channel, err := session.Channel(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { channel.Close() })
	bnet, err := fakeclient.BattleNetOver(channel, session.Welcome.Lobby)
	if err != nil {
		t.Fatal(err)
	}
	if err := bnet.Connect(); err != nil {
		t.Fatal(err)
	}
	if _, err := bnet.Logon(); err != nil {
		t.Fatal(err)
	}
	ticket, addr, err := bnet.Referral()
	if err != nil {
		t.Fatal(err)
	}
	client, err := fakeclient.Dial(addr, schemas, ticket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	if err := client.Announce(schemas.Groups()); err != nil {
		t.Fatal(err)
	}
	if err := client.Login(ticket); err != nil {
		t.Fatal(err)
	}
	friendBotTestPacket(t, client, jamgroups.Friends, 27100)
	return client
}

func friendBotTestActivity(t *testing.T, client *fakeclient.Client, activity content.PresenceActivity) {
	t.Helper()
	_, err := client.Until(func(p fakeclient.Result) bool {
		if p.CRC != jamgroups.Friends || p.ID != 27113 || p.Err != nil {
			return false
		}
		for _, raw := range jamcodec.ListAt(p.Value, "+0x78") {
			record, _ := raw.(jamcodec.Message)
			if jamcodec.UintAt(jamcodec.MessageAt(record, "+0x10"), "+0x0") != accounts.ID("FriendBot") {
				continue
			}
			for _, raw := range jamcodec.ListAt(record, "+0x20") {
				field, _ := raw.(jamcodec.Message)
				val := jamcodec.BytesAt(field, "+0x30")
				if len(val) == 14 && val[0] == 0x3a && val[13] == byte(activity) {
					return true
				}
			}
		}
		return false
	}, 10*time.Second)
	if err != nil {
		t.Fatalf("friend-bot activity %d: %v", activity, err)
	}
}

func friendBotTestPacket(t *testing.T, client *fakeclient.Client, crc, id uint32) jamcodec.Message {
	t.Helper()
	packets, err := client.Until(func(p fakeclient.Result) bool { return p.CRC == crc && p.ID == id }, 20*time.Second)
	if err != nil {
		t.Fatalf("waiting for %X/%d: %v", crc, id, err)
	}
	packet := packets[len(packets)-1]
	if packet.Err != nil {
		t.Fatal(packet.Err)
	}
	return packet.Value
}
