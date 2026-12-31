// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"openwatch/internal/content"
	"openwatch/internal/services"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/voice"
)

// joinParty puts b in a's party, as an accepted invite would.
func joinParty(f *fixture, a, b *player) {
	f.t.Helper()
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	social := f.h.Server.Social
	social.Join(b.account, social.PartyOf(a.account))
}

func newVoiceFixture(t *testing.T, on bool) *fixture {
	t.Helper()
	f := &fixture{t: t}
	f.h = lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		if on {
			s.Voice = voice.NewSigner(voice.Config{Server: "https://voice.example.org/api2", Issuer: "openwatch-test",
				Domain: "vx.example.org", Key: "k", TokenSeconds: 90}, nil)
		}
		f.mm = matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = f.mm
		handlers.Register(s, f.mm)
	}, lobby.Settings{})
	return f
}

// The client's login request (51400) is answered with 51500 of its request number and the player's own account, and
// its channel request (51401) with 51501 of its number and channel name; neither is sent unasked, not even to a party.
func TestVoiceRequestsAreAnsweredWithTheirNumbers(t *testing.T) {
	f := newVoiceFixture(t, true)
	a, b := f.login("Alpha"), f.login("Bravo")
	joinParty(f, a, b)
	for _, got := range a.Collect(300 * time.Millisecond) {
		if got.CRC == jamgroups.Voice {
			t.Fatalf("voice credentials sent unasked: %d", got.ID)
		}
	}

	a.Send(jamgroups.VoiceOut, 51400, jamcodec.Message{"+0x78": true, "+0x7C": uint64(7)})
	login := a.Expect(jamgroups.Voice, 51500).Value
	account := jamcodec.MessageAt(login, "+0x80")
	if jamcodec.UintAt(login, "+0x78") != 7 || jamcodec.UintAt(account, "+0x0") != a.account.ID ||
		jamcodec.UintAt(account, "+0x8") != 0x0100000000000000 {
		t.Fatalf("login answer %v", login)
	}
	creds := jamcodec.MessageAt(login, "+0x90")
	if jamcodec.StringAt(creds, "+0x50") != "https://voice.example.org/api2" ||
		!strings.HasPrefix(jamcodec.StringAt(creds, "+0x28"), "e30.") ||
		!strings.HasPrefix(jamcodec.StringAt(creds, "+0x0"), "ow") {
		t.Fatalf("login credentials %v", creds)
	}

	name := partyVoiceName(f, a)
	a.Send(jamgroups.VoiceOut, 51401, jamcodec.Message{"+0x78": uint64(8), "+0x88": name, "+0xB0": uint64(4)})
	join := a.Expect(jamgroups.Voice, 51501).Value
	if jamcodec.UintAt(join, "+0x78") != 8 || jamcodec.StringAt(join, "+0x80") != name ||
		!strings.HasPrefix(jamcodec.StringAt(jamcodec.MessageAt(join, "+0xA8"), "+0x50"), "sip:confctl-g-openwatch-test."+voice.ChannelName(name)+"@") {
		t.Fatalf("channel answer %v", join)
	}
}

// partyVoiceName is the name the client gives its party's voice channel: its party chat channel's.
func partyVoiceName(f *fixture, a *player) string {
	f.t.Helper()
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	return voice.ChatChannelName(f.h.Server.Social.PartyOf(a.account).ChatChannel())
}

// askChannel sends a 51401 for the named channel and reports whether a 51501 for it came.
func askChannel(p *player, request uint64, name string) bool {
	p.Send(jamgroups.VoiceOut, 51401, jamcodec.Message{"+0x78": request, "+0x88": name, "+0xB0": uint64(4)})
	for _, got := range p.Collect(300 * time.Millisecond) {
		if got.CRC == jamgroups.Voice && got.ID == 51501 && jamcodec.UintAt(got.Value, "+0x78") == request {
			return true
		}
	}
	return false
}

// A join is signed only for the player's own party's channel: another party's, whose id anyone browsing the group finder
// can read, and a name made up get no answer, and the log says so without the name.
func TestAVoiceChannelNotItsOwnGetsNoToken(t *testing.T) {
	f := newVoiceFixture(t, true)
	a, b, c, d := f.login("Alpha"), f.login("Bravo"), f.login("Charlie"), f.login("Delta")
	joinParty(f, a, b)
	joinParty(f, c, d)
	theirs, own := partyVoiceName(f, a), partyVoiceName(f, c)
	if askChannel(c, 1, theirs) || askChannel(c, 2, "party-x") || askChannel(c, 3, "") {
		t.Fatal("a channel that is not its own was signed")
	}
	if !askChannel(c, 4, own) {
		t.Fatal("its own party's channel was not signed")
	}
	log := f.h.Log.Text()
	if strings.Count(log, "Charlie asked to join a channel that is not its own") != 3 || strings.Contains(log, theirs) ||
		!strings.Contains(log, "Charlie: channel credentials of its party channel (request 4") {
		t.Fatalf("log %q", log)
	}
}

// lineupHost is a game host whose match has the lineup the test gives it (seat), which it pushes to the lobby as the
// game server does: a TeamChanged for each player.
type lineupHost struct {
	gamehost.GameHost

	f      *fixture
	mu     sync.Mutex
	match  gamehost.MatchID
	lineup []gamehost.LineupEntry
}

func (h *lineupHost) Lineup(_ context.Context, id gamehost.MatchID) ([]gamehost.LineupEntry, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if id != h.match {
		return nil, nil
	}
	return slices.Clone(h.lineup), nil
}

func (h *lineupHost) seat(entries ...gamehost.LineupEntry) {
	h.mu.Lock()
	h.lineup = entries
	h.mu.Unlock()
	for _, e := range entries {
		pushTeam(h.f, e.Account, h.match, e.Team)
	}
}

// inMatch puts the players in the chat of one match, as its start does, with the game server's lineup in host's hands.
func inMatch(f *fixture, players ...*player) *lineupHost {
	f.t.Helper()
	host := &lineupHost{GameHost: f.h.Server.Game, f: f, match: gamehost.MatchID{0x6383B31BD42609A6, 0x45391457A91EBF21}}
	var list []*accounts.Account
	for _, p := range players {
		list = append(list, p.account)
	}
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	f.h.Server.Game = host
	f.h.Server.Social.OpenMatchChat([2]uint64{uint64(host.match[0]), uint64(host.match[1])}, list)
	return host
}

// teamChat is the chat channel of a team of the lineupHost's match.
func teamChat(host *lineupHost, team int) jamcodec.Message {
	return jamcodec.Message{"+0x0": jamcodec.ID16Hi(uint64(host.match[0]), uint64(host.match[1])), "+0x10": 5, "+0x14": team}
}

// While a player plays in a match, its team's channel is its own too: the one named after the chat channel of the team
// the game server has it on now, not the other team's, and not once the game no longer seats it.
func TestATeamsVoiceChannelIsItsOwnWhileTheGameSeatsIt(t *testing.T) {
	f := newVoiceFixture(t, true)
	a, b := f.login("Alpha"), f.login("Bravo")
	host := inMatch(f, a, b)
	host.seat(gamehost.LineupEntry{Account: a.account.ID, Team: 0}, gamehost.LineupEntry{Account: b.account.ID, Team: 1})
	blue, red := voice.ChatChannelName(teamChat(host, 0)), voice.ChatChannelName(teamChat(host, 1))
	if blue != "iR91ZbcRCXPLOUmEIo3m+Q==" {
		t.Fatalf("the team channel's name is %q", blue)
	}
	if !askChannel(a, 1, blue) || askChannel(a, 2, red) || !askChannel(b, 3, red) || askChannel(b, 4, blue) {
		t.Fatal("a team's channel went to the wrong team")
	}
	host.seat(gamehost.LineupEntry{Account: a.account.ID, Team: 1}, gamehost.LineupEntry{Account: b.account.ID, Team: 1})
	if askChannel(a, 5, blue) || !askChannel(a, 6, red) {
		t.Fatal("the channel did not follow the team the game server moved the player to")
	}
	host.seat(gamehost.LineupEntry{Account: b.account.ID, Team: 1}, gamehost.LineupEntry{Account: a.account.ID, Team: gamehost.SpectatorTeam})
	if askChannel(a, 7, red) || askChannel(a, 8, blue) {
		t.Fatal("a player the match no longer seats on a team was signed its channel")
	}
	if !strings.Contains(f.h.Log.Text(), "Alpha: channel credentials of its team channel (request 1") {
		t.Fatalf("log %q", f.h.Log.Text())
	}
}

// memberRecords are the 51502 a player got within a moment: the accounts they name.
func memberRecords(p *player) []uint64 {
	var out []uint64
	for _, got := range p.Collect(300 * time.Millisecond) {
		if got.CRC == jamgroups.Voice && got.ID == 51502 {
			out = append(out, jamcodec.UintAt(jamcodec.MessageAt(got.Value, "+0x78"), "+0x0"))
		}
	}
	return out
}

// report is a 51402 of the channel number asking who the member of that voice user name is.
func report(number uint64, kind uint64, asked string) jamcodec.Message {
	return jamcodec.Message{"+0x78": asked, "+0xA0": number, "+0xA4": kind}
}

// A member who reports its team's voice channel (51402 with that channel's number) and asks about a member of it gets
// that member's record, with the team's chat channel, and nothing else: no record of its own unasked, none for a
// member it did not name, none for one of the other team, and nobody else is told anything.
func TestTeamMembersInOneVoiceChannelAreToldWhoIsWho(t *testing.T) {
	f := newVoiceFixture(t, true)
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	host := inMatch(f, a, b, c)
	host.seat(gamehost.LineupEntry{Account: a.account.ID, Team: 0}, gamehost.LineupEntry{Account: b.account.ID, Team: 0},
		gamehost.LineupEntry{Account: c.account.ID, Team: 1})
	number := uint64(voice.ChannelNumber(voice.ChatChannelName(teamChat(host, 0))))
	name := func(p *player) string { return fmt.Sprintf("ow%016x", p.account.ID) }
	a.Send(jamgroups.VoiceOut, 51402, report(number, 5, name(b)))
	got := a.Expect(jamgroups.Voice, 51502).Value
	chat := jamcodec.MessageAt(got, "+0xC0")
	if jamcodec.UintAt(jamcodec.MessageAt(got, "+0x78"), "+0x0") != b.account.ID || jamcodec.StringAt(got, "+0x90") != name(b) ||
		jamcodec.UintAt(got, "+0xB8") != number || jamcodec.UintAt(chat, "+0x10") != 5 || jamcodec.UintAt(chat, "+0x14") != 0 ||
		jamcodec.UintAt(jamcodec.MessageAt(chat, "+0x0"), "+0x0") != uint64(host.match[0]) {
		t.Fatalf("b's member record %v", got)
	}
	if more := memberRecords(a); len(more) != 0 {
		t.Fatalf("a got more records: %x", more)
	}
	if told := memberRecords(b); len(told) != 0 {
		t.Fatalf("b was told %x unasked", told)
	}
	a.Send(jamgroups.VoiceOut, 51402, report(number, 5, name(a))) // its own, when it asks
	if got := memberRecords(a); len(got) != 1 || got[0] != a.account.ID {
		t.Fatalf("a's own record: %x", got)
	}
	for _, asked := range []string{name(c), "x", ""} { // the other team's, and names no member has
		a.Send(jamgroups.VoiceOut, 51402, report(number, 5, asked))
		if got := memberRecords(a); len(got) != 0 {
			t.Fatalf("asked about %q, got %x", asked, got)
		}
	}
	c.Send(jamgroups.VoiceOut, 51402, report(number, 5, name(a)))
	for _, got := range c.Collect(300 * time.Millisecond) {
		if got.CRC == jamgroups.Voice {
			t.Fatalf("a member of the other team reporting this channel was told %d %v", got.ID, got.Value)
		}
	}
}

func TestWithoutVoiceSettingsRequestsGoUnanswered(t *testing.T) {
	f := newVoiceFixture(t, false)
	a := f.login("Alpha")
	a.Send(jamgroups.VoiceOut, 51400, jamcodec.Message{"+0x78": true, "+0x7C": uint64(7)})
	for _, got := range a.Collect(300 * time.Millisecond) {
		if got.CRC == jamgroups.Voice {
			t.Fatalf("answered %d with no voice settings", got.ID)
		}
	}
	if !strings.Contains(f.h.Log.Text(), "asked for its login (request 7); the server has no voice settings") {
		t.Fatalf("log %q", f.h.Log.Text())
	}
}

// A party member who reports its party's voice channel (51402) and asks about a member of it gets that member's record
// only: the player, its member name, the channel's number and the party's chat channel; the asker's own record is not
// sent first and the other members are told nothing.
func TestPartyMembersInOneVoiceChannelAreToldWhoIsWho(t *testing.T) {
	f := newVoiceFixture(t, true)
	a, b := f.login("Alpha"), f.login("Bravo")
	joinParty(f, a, b)
	party := f.h.Server.Social.PartyIfAny(a.account).PartyID
	asked := fmt.Sprintf("ow%016x", b.account.ID)
	a.Send(jamgroups.VoiceOut, 51402, report(1641203678, 4, asked))
	got := a.Expect(jamgroups.Voice, 51502).Value
	if jamcodec.UintAt(jamcodec.MessageAt(got, "+0x78"), "+0x0") != b.account.ID || jamcodec.StringAt(got, "+0x90") != asked ||
		jamcodec.UintAt(got, "+0xB8") != 1641203678 ||
		jamcodec.UintAt(jamcodec.MessageAt(jamcodec.MessageAt(got, "+0xC0"), "+0x0"), "+0x0") != party[0] {
		t.Fatalf("b's member record %v", got)
	}
	if more, told := memberRecords(a), memberRecords(b); len(more) != 0 || len(told) != 0 {
		t.Fatalf("more records: a %x, b %x", more, told)
	}
	a.Send(jamgroups.VoiceOut, 51402, report(1641203678, 4, "ow0000000000000999")) // not a member of the party
	if got := memberRecords(a); len(got) != 0 {
		t.Fatalf("a record for a member not in the party: %x", got)
	}
}

// A session's voice credentials requests are answered VoiceAskBurst of each kind a minute; past it they go unanswered,
// logged once, so that a client cannot have the lobby sign tokens without end.
func TestVoiceRequestsAreBoundedPerSession(t *testing.T) {
	f := newVoiceFixture(t, true)
	a := f.login("Alpha")
	for i := 0; i < lobby.VoiceAskBurst+3; i++ {
		a.Send(jamgroups.VoiceOut, 51400, jamcodec.Message{"+0x78": true, "+0x7C": uint64(100 + i)})
	}
	answered := 0
	for _, got := range a.Collect(500 * time.Millisecond) {
		if got.CRC == jamgroups.Voice && got.ID == 51500 {
			answered++
		}
	}
	if answered != lobby.VoiceAskBurst {
		t.Fatalf("%d logins answered, want %d", answered, lobby.VoiceAskBurst)
	}
	if n := strings.Count(f.h.Log.Text(), "voice logins in a minute"); n != 1 {
		t.Fatalf("%d refusal lines, want 1: %q", n, f.h.Log.Text())
	}
	// channels are counted apart
	name := partyVoiceName(f, a)
	if !askChannel(a, 1, name) {
		t.Fatal("a channel request after the logins was not answered")
	}
}

// roomsRecorder is a lobby.VoiceRooms that keeps every leave: the account and the voice channel's name, as the lobby
// names it when it signs a join (voice.ChatChannelName).
type roomsRecorder struct {
	mu   sync.Mutex
	left [][2]string // {account id in hex, channel name}
}

func (r *roomsRecorder) Leave(account uint64, chat content.Message) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.left = append(r.left, [2]string{strconv.FormatUint(account, 16), voice.ChatChannelName(chat)})
}

// has reports whether the account left the voice room of chat, waiting a moment for it.
func (r *roomsRecorder) has(account uint64, chat content.Message) bool {
	want := [2]string{strconv.FormatUint(account, 16), voice.ChatChannelName(chat)}
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		r.mu.Lock()
		found := slices.Contains(r.left, want)
		r.mu.Unlock()
		if found {
			return true
		}
	}
	return false
}

func withRooms(f *fixture) *roomsRecorder {
	r := &roomsRecorder{}
	f.h.Server.VoiceRooms = r
	return r
}

// .team2 takes the player out of the old team's voice room, and its game leaving the match out of the new one's.
func TestATeamMoveLeavesTheOldTeamsVoiceRoom(t *testing.T) {
	f := newVoiceFixture(t, true)
	rooms := withRooms(f)
	a := f.login("Alpha")
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	practice(f, a)
	chatsUntilHandoff(t, a)
	id := matchOf(f, a)
	match := matchKey(id)
	f.h.Game.Connect(a.account.ID)
	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": jamcodec.Message{}, "+0x90": ".team2", "+0xB8": 0})
	a.Expect(jamgroups.ChatIn, 20402)
	if !rooms.has(a.account.ID, services.TeamChannel(match, 0)) {
		t.Fatalf("not taken out of team 1's voice room: %v", rooms.left)
	}
	f.h.Server.LockState()
	handlers.GameLeft(f.h.Server, gamehost.Left{Account: a.account.ID, Match: id})
	f.h.Server.UnlockState()
	if !rooms.has(a.account.ID, services.TeamChannel(match, 1)) {
		t.Fatalf("not taken out of team 2's voice room when its game left: %v", rooms.left)
	}
}

// Leaving a party, being removed from it, and logging out take the player out of the party's voice room.
func TestLeavingAPartyLeavesItsVoiceRoom(t *testing.T) {
	f := newVoiceFixture(t, true)
	rooms := withRooms(f)
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	joinParty(f, a, b)
	joinParty(f, a, c)
	f.h.Server.LockState()
	chat := f.h.Server.Social.PartyOf(a.account).ChatChannel()
	f.h.Server.UnlockState()

	b.Send(jamgroups.PartyOut, 22107, jamcodec.Message{}) // b leaves
	if !rooms.has(b.account.ID, chat) {
		t.Fatalf("b's leave: %v", rooms.left)
	}
	a.Send(jamgroups.PartyOut, 22105, jamcodec.Message{"+0x78": jamcodec.ID16(c.account.ID)}) // the leader removes c
	if !rooms.has(c.account.ID, chat) {
		t.Fatalf("c's removal: %v", rooms.left)
	}
	joinParty(f, a, b)
	a.Close() // the leader logs out: the party it leaves is its own
	if !rooms.has(a.account.ID, chat) {
		t.Fatalf("a's logout: %v", rooms.left)
	}
}

// Without a built-in voice server (voice off, or the Vivox cloud) the lobby has no rooms to take anyone out of, and a
// move or a leave goes on as before.
func TestWithoutABuiltinServerNoRoomIsLeft(t *testing.T) {
	f := newVoiceFixture(t, true) // the Vivox cloud: VoiceRooms is nil
	a, b := f.login("Alpha"), f.login("Bravo")
	joinParty(f, a, b)
	b.Send(jamgroups.PartyOut, 22107, jamcodec.Message{})
	b.Collect(300 * time.Millisecond)
	if f.h.Server.VoiceRooms != nil {
		t.Fatal("a Vivox lobby has voice rooms")
	}
}

// Catches: a hosted built-in voice server that sends a friend to loopback, the friend's own PC, because the login
// answer was not signed with the host the friend dialed (lobby.Server.ReachHost, as the lobby's and game's addresses).
// Oracle: voice.Signer's contract: with Dialed, the API base and the token's h name the dialed IPv4 host, and a player
// who dialed none (the host's own game) keeps the configured server.
func TestALoginIsSentToTheHostItsPlayerDialed(t *testing.T) {
	f := &fixture{t: t}
	f.h = lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		s.Voice = voice.NewSigner(voice.Config{Server: "http://127.0.0.1:13729/api2", Issuer: "openwatch-test",
			Domain: "vx.example.org", Key: "k", TokenSeconds: 90, HTTPPort: 13729, Dialed: true}, nil)
		s.ReachHost = func(account string) string {
			if account == "Alpha" {
				return "198.51.100.4"
			}
			return ""
		}
		f.mm = matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = f.mm
		handlers.Register(s, f.mm)
	}, lobby.Settings{})
	for _, c := range []struct{ name, api, host string }{
		{"Alpha", "http://198.51.100.4:13729/api2", "198.51.100.4"},
		{"Bravo", "http://127.0.0.1:13729/api2", ""},
	} {
		p := f.login(c.name)
		p.Send(jamgroups.VoiceOut, 51400, jamcodec.Message{"+0x78": true, "+0x7C": uint64(7)})
		creds := jamcodec.MessageAt(p.Expect(jamgroups.Voice, 51500).Value, "+0x90")
		if got := jamcodec.StringAt(creds, "+0x50"); got != c.api {
			t.Errorf("%s is sent to the voice API %q, want %q", c.name, got, c.api)
		}
		parts := strings.Split(jamcodec.StringAt(creds, "+0x28"), ".")
		if len(parts) != 3 {
			t.Fatalf("%s's token %q", c.name, jamcodec.StringAt(creds, "+0x28"))
		}
		raw, err := base64.RawURLEncoding.DecodeString(parts[1])
		var claims struct {
			H string `json:"h"`
		}
		if err != nil || json.Unmarshal(raw, &claims) != nil || claims.H != c.host {
			t.Errorf("%s's token claims %s, want h %q", c.name, raw, c.host)
		}
	}
}

// inRoomMatch is inMatch for the match of a custom game room of the players' party, Alpha's, with the room's Match
// Voice Chat (+0x1EC, Settings > Lobby) on or off.
func inRoomMatch(f *fixture, matchVoiceChat bool, players ...*player) *lineupHost {
	f.t.Helper()
	for _, p := range players[1:] {
		joinParty(f, players[0], p)
	}
	host := inMatch(f, players...)
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	party := f.h.Server.Social.PartyOf(players[0].account)
	party.Custom = services.NewCustomRoom(party)
	room := party.Custom
	room.Match = [2]int64(host.match)
	if room.Settings == nil {
		room.Settings = jamcodec.Message{}
	}
	room.Settings["+0x1EC"] = matchVoiceChat
	return host
}

// A match's voice channel is signed only where the client offers it: a custom game room's match with the room's Match
// Voice Chat on. Off (its default), or a match of no room (matchmade, admin start), a 51401 of that name gets no token,
// so no one joins a voice room of both teams there.
func TestAMatchsVoiceChannelIsSignedOnlyWithTheRoomsMatchVoiceChatOn(t *testing.T) {
	for _, c := range []struct {
		name string
		room bool
	}{{"room with Match Voice Chat off", true}, {"no room", false}} {
		t.Run(c.name, func(t *testing.T) {
			f := newVoiceFixture(t, true)
			a, b := f.login("Alpha"), f.login("Bravo")
			var host *lineupHost
			if c.room {
				host = inRoomMatch(f, false, a, b)
			} else {
				host = inMatch(f, a, b)
			}
			host.seat(gamehost.LineupEntry{Account: a.account.ID, Team: 0}, gamehost.LineupEntry{Account: b.account.ID, Team: 1})
			if askChannel(a, 1, voice.ChatChannelName(matchChat(host))) {
				t.Fatal("the match's voice channel was signed")
			}
		})
	}
}

// matchChat is the chat channel of the lineupHost's match (a custom game's "Match" channel).
func matchChat(host *lineupHost) jamcodec.Message {
	return jamcodec.Message{"+0x0": jamcodec.ID16Hi(uint64(host.match[0]), uint64(host.match[1])), "+0x10": 6, "+0x14": 0}
}

// Catches: a player picking its match's voice channel waited 10 s for credentials that never came (the 1.74 client logged
// "Join channel expired", 2026-12-04). The match's channel is its own while its chat is the match's: signed, its
// members told who is who, and not signed to a player of another match or once its game left.
func TestAMatchsVoiceChannelIsItsOwnWhileInItsChat(t *testing.T) {
	f := newVoiceFixture(t, true)
	rooms := withRooms(f)
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	host := inRoomMatch(f, true, a, b)
	host.seat(gamehost.LineupEntry{Account: a.account.ID, Team: 0}, gamehost.LineupEntry{Account: b.account.ID, Team: 1})
	name := voice.ChatChannelName(matchChat(host))
	if !askChannel(a, 1, name) || !askChannel(b, 2, name) || askChannel(c, 3, name) {
		t.Fatal("the match's channel went to the wrong players")
	}
	if !strings.Contains(f.h.Log.Text(), "Alpha: channel credentials of its match channel (request 1") {
		t.Fatalf("log %q", f.h.Log.Text())
	}
	number := uint64(voice.ChannelNumber(name))
	a.Send(jamgroups.VoiceOut, 51402, report(number, 6, fmt.Sprintf("ow%016x", b.account.ID)))
	got := a.Expect(jamgroups.Voice, 51502).Value
	if jamcodec.UintAt(jamcodec.MessageAt(got, "+0x78"), "+0x0") != b.account.ID || jamcodec.UintAt(got, "+0xB8") != number ||
		jamcodec.UintAt(jamcodec.MessageAt(got, "+0xC0"), "+0x10") != 6 {
		t.Fatalf("b's member record %v", got)
	}
	f.h.Server.LockState()
	handlers.GameLeft(f.h.Server, gamehost.Left{Account: a.account.ID, Match: host.match})
	f.h.Server.UnlockState()
	if !rooms.has(a.account.ID, matchChat(host)) {
		t.Fatalf("not taken out of the match's voice room when its game left: %v", rooms.left)
	}
	if askChannel(a, 4, name) {
		t.Fatal("a player whose game left the match was signed its channel")
	}
}

// Match Voice Chat turned off while the room plays its match takes everyone out of the match's voice room: the voice
// server refuses the join tokens signed while it was on.
func TestMatchVoiceChatTurnedOffMidMatchEmptiesTheMatchsVoiceRoom(t *testing.T) {
	f := newVoiceFixture(t, true)
	rooms := withRooms(f)
	a, b := f.login("Alpha"), f.login("Bravo")
	host := inRoomMatch(f, true, a, b)
	host.seat(gamehost.LineupEntry{Account: a.account.ID, Team: 0}, gamehost.LineupEntry{Account: b.account.ID, Team: 1})
	name := voice.ChatChannelName(matchChat(host))
	if !askChannel(a, 1, name) || !askChannel(b, 2, name) {
		t.Fatal("the match's channel was not signed with Match Voice Chat on")
	}
	settings := f.room(a).Settings
	off := jamcodec.Message{}
	for k, v := range settings {
		off[k] = v
	}
	off["+0x1EC"] = false
	a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": off})
	for end := time.Now().Add(3 * time.Second); !rooms.has(a.account.ID, matchChat(host)) || !rooms.has(b.account.ID, matchChat(host)); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("Match Voice Chat off did not empty the match's voice room: %v", rooms.left)
		}
	}
	if askChannel(b, 3, name) {
		t.Fatal("the match's channel was signed with Match Voice Chat off")
	}
}
