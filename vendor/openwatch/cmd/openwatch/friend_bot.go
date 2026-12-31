// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"openwatch/internal/bnet/protocol"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/fakeclient"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/paths"
	"openwatch/internal/signon"
)

const friendBotCommands = "online, away, busy, offline, group, leave-group, custom, practice, tutorial, quickplay, competitive, versus-ai, arcade, leave, quit"

func runFriendBot(ctx context.Context, args []string, in io.Reader, out, stderr io.Writer) int {
	flags := flag.NewFlagSet("friend-bot", flag.ContinueOnError)
	flags.SetOutput(stderr)
	address := flags.String("server", "", "sign-in address of the hosted test server")
	account := flags.String("account", "FriendBot", "test account login")
	tester := flags.String("tester", "", "account handle (NAME#1234) of the player whose requests the bot accepts")
	fromStdin := flags.Bool("password-stdin", false, "read the account password from the first line of stdin")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || *address == "" || !strings.Contains(*tester, "#") {
		fmt.Fprintln(stderr, "friend-bot needs --server HOST:PORT and --tester NAME#1234")
		return 2
	}
	password, err := readPassword(fmt.Sprintf("password of %q: ", *account), *fromStdin, in, out)
	defer clear(password)
	if err == nil {
		err = playFriendBot(ctx, *address, *account, *tester, password, in, out)
	}
	if err != nil && ctx.Err() == nil {
		fmt.Fprintln(stderr, "friend-bot:", err)
		return 1
	}
	return 0
}

func playFriendBot(ctx context.Context, address, account, tester string, password []byte, in io.Reader, out io.Writer) error {
	data, err := paths.FindData()
	if err != nil {
		return err
	}
	heroes, err := catalog.LoadGameHeroes(data)
	if err != nil {
		return err
	}
	hero := heroes.Fallback().GUID
	if hero == 0 {
		return errors.New("friend-bot needs a playable hero in the game data")
	}
	schemas, err := fakeclient.LoadSchemas(data)
	if err != nil {
		return err
	}
	codec, err := messages.Load(data)
	if err != nil {
		return err
	}
	session, err := signon.SignIn(ctx, address, account, password)
	clear(password)
	if err != nil {
		return err
	}
	channel, err := session.Channel(ctx)
	if err != nil {
		return err
	}
	defer channel.Close()
	bnet, err := fakeclient.BattleNetOver(channel, session.Welcome.Lobby)
	if err != nil {
		return err
	}
	if err := bnet.Connect(); err != nil {
		return err
	}
	logon, err := bnet.Logon()
	if err != nil {
		return err
	}
	signIn, lobby, err := bnet.Referral()
	if err != nil {
		return err
	}
	client, err := fakeclient.Dial(lobby, schemas, signIn)
	if err != nil {
		if session.Reached().IsLoopback() && errors.Is(err, io.EOF) {
			return fmt.Errorf("the loopback lobby only accepts the game executable. Use the network address of a hosted test server: %w", err)
		}
		return err
	}
	defer client.Close()
	if err := client.Announce(schemas.Groups()); err != nil {
		return err
	}
	if err := client.Login(signIn); err != nil {
		return err
	}
	bot := friendBot{client: client, codec: codec, hero: hero, tester: tester, out: out}
	defer bot.stopGame()
	commands := make(chan string)
	go func() {
		defer close(commands)
		input := bufio.NewScanner(in)
		for input.Scan() {
			select {
			case commands <- strings.ToLower(strings.TrimSpace(input.Text())):
			case <-ctx.Done():
				return
			}
		}
	}()
	keepAlive := time.NewTicker(20 * time.Second)
	defer keepAlive.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case command, ok := <-commands:
			if command == "quit" || !ok {
				return nil
			}
			if err := bot.command(command); err != nil {
				fmt.Fprintln(out, err)
			}
		case <-keepAlive.C:
			if err := bnet.KeepAlive(); err != nil {
				return err
			}
		default:
			incoming, err := client.Until(func(fakeclient.Result) bool { return true }, 150*time.Millisecond)
			if errors.Is(err, fakeclient.ErrReceiveTimeout) {
				continue
			}
			if err != nil {
				return err
			}
			packet := incoming[0]
			if packet.CRC == jamgroups.Friends && packet.ID == 27100 && packet.Err == nil {
				fmt.Fprintf(out, "Add %s in Friends. Commands: %s\n", logon.BattleTag, friendBotCommands)
			}
			if err := bot.receive(ctx, packet); err != nil {
				fmt.Fprintln(out, err)
			}
		}
	}
}

type friendBot struct {
	client      *fakeclient.Client
	codec       *messages.Codec
	hero        uint64
	out         io.Writer
	tester      string
	testerID    jamcodec.Message
	room        jamcodec.Message
	making      bool
	queue       uint64
	stopGameRun context.CancelFunc
}

func (b *friendBot) stopGame() {
	if b.stopGameRun != nil {
		b.stopGameRun()
		b.stopGameRun = nil
	}
}

func (b *friendBot) command(command string) error {
	send := b.client.Send
	var status int
	switch command {
	case "online":
		status = content.StatusOnline
	case "away":
		status = content.StatusAway
	case "busy":
		status = content.StatusBusy
	case "offline":
		status = content.StatusOffline
	case "group":
		if b.testerID == nil {
			return errors.New("add the bot as a friend before inviting your account")
		}
		return send(jamgroups.PartyOut, 22102, jamcodec.Message{"+0x78": b.testerID})
	case "leave-group":
		return send(jamgroups.PartyOut, 22107, jamcodec.Message{})
	case "custom", "practice", "tutorial":
		var kind uint64 = 1
		switch command {
		case "practice":
			kind = 2
		case "tutorial":
			kind = 3
		}
		if err := send(jamgroups.GameRequest, 24000, jamcodec.Message{
			"+0x78": kind, "+0x80": "Friend bot test", "+0xA8": uint64(4),
		}); err != nil {
			return err
		}
		b.making = kind == 1
		return nil
	case "quickplay":
		return b.search(guidname.CardQuickPlay)
	case "competitive":
		return b.search(guidname.CardCompetitiveSeason32OpenQueue)
	case "versus-ai":
		return b.search(guidname.CardPlayVsAIAILevel1)
	case "arcade":
		return b.search(guidname.CardMysteryHeroes)
	case "leave":
		if b.room != nil {
			if err := send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{"+0x78": b.room}); err != nil {
				return err
			}
			b.room = nil
		}
		if b.queue != 0 {
			if err := send(jamgroups.Matchmake, 44102, jamcodec.Message{"+0x78": friendBotQueue(b.queue)}); err != nil {
				return err
			}
			b.queue = 0
		}
		b.stopGame()
		return nil
	default:
		fmt.Fprintln(b.out, friendBotCommands)
		return nil
	}
	return send(jamgroups.FriendsOut, 27011, jamcodec.Message{"+0x78": uint64(status)})
}

func (b *friendBot) search(card uint64) error {
	if err := b.client.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": friendBotQueue(card)}); err != nil {
		return err
	}
	b.queue = card
	if card == guidname.CardQuickPlay {
		return b.client.Send(jamgroups.Matchmake, 44103, jamcodec.Message{
			"+0x78": []any{uint64(1), uint64(2), uint64(3)},
		})
	}
	return nil
}

func friendBotQueue(card uint64) jamcodec.Message {
	return jamcodec.Message{
		"+0x0":  jamcodec.Message{"+0x0": card, "+0x8": uint64(0), "+0x10": uint64(0), "+0x18": uint64(0)},
		"+0x20": 0, "+0x24": 15959616, "+0x28": 16025156,
	}
}

func friendBotInviter(record jamcodec.Message, tester string) jamcodec.Message {
	if !strings.EqualFold(jamcodec.StringAt(record, "+0x30"), tester) {
		return nil
	}
	id := jamcodec.MessageAt(record, "+0x0")
	if jamcodec.UintAt(id, "+0x0") == 0 {
		return nil
	}
	return id
}

func (b *friendBot) accept(record jamcodec.Message) error {
	inviter := friendBotInviter(record, b.tester)
	if inviter == nil {
		return nil
	}
	b.testerID = inviter
	return b.client.Send(jamgroups.FriendsOut, 27001, jamcodec.Message{"+0x78": 1, "+0x80": inviter, "+0x90": 0})
}

func (b *friendBot) rememberTester(records []any) {
	for _, raw := range records {
		record, _ := raw.(jamcodec.Message)
		for _, raw := range jamcodec.ListAt(record, "+0x20") {
			field, _ := raw.(jamcodec.Message)
			value := jamcodec.BytesAt(field, "+0x30")
			if len(value) < 2 || value[0] != protocol.VariantV1StringValue<<3|2 {
				continue
			}
			n, size := binary.Uvarint(value[1:])
			if size > 0 && n == uint64(len(value)-1-size) && bytes.EqualFold(value[1+size:], []byte(b.tester)) {
				b.testerID = jamcodec.MessageAt(record, "+0x0")
				return
			}
		}
	}
}

func (b *friendBot) receive(ctx context.Context, packet fakeclient.Result) error {
	if packet.Err != nil {
		return nil
	}
	value := packet.Value
	switch {
	case packet.CRC == jamgroups.Friends && packet.ID == 27100:
		b.rememberTester(jamcodec.ListAt(value, "+0xA8"))
		for _, raw := range jamcodec.ListAt(value, "+0x90") {
			record, _ := raw.(jamcodec.Message)
			if err := b.accept(record); err != nil {
				return err
			}
		}
	case packet.CRC == jamgroups.Friends && packet.ID == 27107:
		return b.accept(jamcodec.MessageAt(value, "+0x78"))
	case packet.CRC == jamgroups.Friends && packet.ID == 27113:
		b.rememberTester(jamcodec.ListAt(value, "+0x78"))
	case packet.CRC == jamgroups.Party && packet.ID == 20704:
		id := jamcodec.MessageAt(value, "+0x78")
		if b.testerID != nil && jamcodec.UintAt(id, "+0x0") == jamcodec.UintAt(b.testerID, "+0x0") {
			return b.client.Send(jamgroups.PartyOut, 22108, jamcodec.Message{"+0x78": id})
		}
	case packet.CRC == jamgroups.MatchLobby && packet.ID == 53000 && b.making:
		state := jamcodec.MessageAt(value, "+0x78")
		if jamcodec.UintAt(state, "+0x60") == 1 {
			b.room = jamcodec.MessageAt(state, "+0x30")
		}
	case packet.CRC == jamgroups.MatchLobby && packet.ID == 53002 && b.making && b.room != nil:
		b.making = false
		return b.client.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": 1})
	case packet.CRC == jamgroups.MatchLobby && packet.ID == 53000 && b.queue != 0:
		if state := jamcodec.MessageAt(value, "+0x78"); jamcodec.UintAt(state, "+0x60") == 4 {
			return b.client.Send(jamgroups.MatchLobbyOut, 52903, jamcodec.Message{"+0x78": true})
		}
	case packet.CRC == jamgroups.Handoff && packet.ID == 20600:
		b.stopGame()
		b.queue = 0
		stop, err := startFriendBotGame(ctx, value, b.codec, b.hero)
		if err != nil {
			return err
		}
		b.stopGameRun = stop
		fmt.Fprintln(b.out, "Bot joined the game")
	case packet.CRC == jamgroups.ChatIn && packet.ID == 20400:
		if text := jamcodec.StringAt(value, "+0x100"); strings.HasPrefix(text, "Server: ") {
			fmt.Fprintln(b.out, text)
		}
	}
	return nil
}
