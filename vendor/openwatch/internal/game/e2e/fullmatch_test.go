// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/app"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/link"
	"openwatch/internal/game/match"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/server"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/statescript"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

// The whole way of full matches played at once, on real sockets and in real time: twelve accounts per match log in to the lobby over
// TCP and search Quick Play with their roles, the matchmaker pops the queue once per match, and each game reads its 20600 through the
// client's schemas and connects to the game server with the address and keys it found there. The games of each match pick, fight
// together, and are sent home when the mode graph has ended their match; they leave (FIN), each lobby client gets its result and the
// menu back, and all of them search again and are sent to new matches.
//
// It catches what the offline runs cannot see: they make their matches with CreateMatch and never read a lobby. What it cannot
// see: a real client's own code, real links, the password sign-in (lobbytest issues its sign-ins directly) and voice.
//
// OPENWATCH_FULLMATCH is the number of matches at once; it runs only when set, for a few minutes, and needs the install.
//
//	OPENWATCH_FULLMATCH=4 go test ./internal/game/e2e -run '^TestTwelveAccountsPlayThroughTheLobby$' -v -timeout 20m

const (
	fullSeats    = 12
	fullWarmup   = 45 * time.Second
	fullPopWait  = time.Minute
	fullHomeWait = 30 * time.Second
)

// fullEndCap is how long a match has to end once its fight is over, and fullEndLeaves that its games then leave instead of failing the
// run: its phases are cut short by time, and a mode won by what the players do may not end by time.
var (
	fullEndCap    = 5 * time.Minute
	fullEndLeaves bool
)

// fullRun is the run the full matches play, and whether the queue rotates its maps from there instead of staying on it.
var (
	fullRun    = "Hybrid on King's Row"
	fullRotate bool
)

// fullFight is how long the matches fight, and fullSpread that the bodies are put a fighting distance apart once in a while instead
// of gathered on one spot with full ultimates every few seconds.
var (
	fullFight  = 30 * time.Second
	fullSpread bool
)

// fullHeroes are the heroes the seats pick, by the role they queued with (1 damage, 2 tank, 3 support): the server refuses a pick of another role.
var fullHeroes = map[int][]string{
	1: {"Soldier: 76", "Tracer", "Genji", "Widowmaker"},
	2: {"Reinhardt", "Winston", "Zarya", "Roadhog"},
	3: {"Mercy", "Lúcio", "Ana", "Moira"},
}

// fullSeat is one account: its lobby client, and its game once the lobby has sent it to a match.
type fullSeat struct {
	name    string
	account uint64
	role    int
	hero    uint64
	client  *lobbytest.Client
	source  net.IP                                        // the address its game sends from: one per match, as the server's packet budget is per address and all the games of a run are on this machine
	link    loadOptions                                   // the ping, jitter and loss of its game's link (none: answers at once)
	script  func(g *loadGame, tick uint32, fighting bool) // how it plays (nil: fightScript)
	game    *loadGame
	far     *farGames // holds its game in the clients' process (nil: game, here)
	human   int       // the stressHuman the clients' process plays it by, plus one
	left    bool      // its game left a match that had not ended
	index   int
	again   atomic.Bool // its pawn dropped at a round's reset: the screen is open, it picks again
	fight   atomic.Bool // its game fires and uses its abilities
	stop    chan struct{}
	played  sync.WaitGroup
}

// begin has the seat's game answer the server's frames, from now until halt.
func (seat *fullSeat) begin(t *testing.T) {
	seat.stop = make(chan struct{})
	seat.played.Add(1)
	go func() {
		defer seat.played.Done()
		seat.game.play(seat.stop, func(g *loadGame, tick uint32) {
			if seat.again.Swap(false) {
				if err := g.queue(messages.GameMessageID, pickMessage(seat.hero)); err != nil {
					t.Errorf("%s picks again: %v", seat.name, err)
				}
			}
			if seat.script != nil {
				seat.script(g, tick, seat.fight.Load())
				return
			}
			g.fightScript(seat.index, tick, seat.fight.Load())
		})
	}()
}

// halt ends the game's answers; a seat not playing has none.
func (seat *fullSeat) halt() {
	if seat.far != nil {
		if _, err := seat.far.ask(farAsk{Op: "halt", Name: seat.name}); err != nil {
			fmt.Printf("%s's game, halt: %v\n", seat.name, err)
		}
		return
	}
	if seat.stop != nil {
		close(seat.stop)
		seat.played.Wait()
		seat.stop = nil
	}
}

func TestTwelveAccountsPlayThroughTheLobby(t *testing.T) {
	if os.Getenv("OPENWATCH_FULLMATCH") == "" {
		t.Skip("the full matches run with OPENWATCH_FULLMATCH set to how many at once")
	}
	count, err := strconv.Atoi(os.Getenv("OPENWATCH_FULLMATCH"))
	if err != nil || count < 1 || count > 26 {
		t.Fatalf("OPENWATCH_FULLMATCH=%q: a number of matches from 1 to 26", os.Getenv("OPENWATCH_FULLMATCH"))
	}
	s, srv, h, log := fullServers(t, lobby.Settings{})

	// Six on each team: Quick Play is a role queue of two of each role, so each account brings the role its seat needs.
	seats := make([]*fullSeat, fullSeats*count)
	for i := range seats {
		name := "Player" + string(rune('A'+i/fullSeats)) + string(rune('A'+i%fullSeats))
		c := h.Login(name)
		if _, err := awaitAll(c, fullPopWait, 20500, 20502, 20505); err != nil {
			t.Fatalf("%s's login: %v\n%s", name, err, h.Log.Text())
		}
		seats[i] = newFullSeat(t, s, h, name, c, i)
	}
	t.Logf("%d accounts logged in", len(seats))

	began := time.Now()
	first := searchAndPop(t, h, seats, count)
	t.Logf("%d matches popped and connected in %v", len(first), time.Since(began).Round(time.Millisecond))

	t.Run("play", func(t *testing.T) {
		for id, group := range first {
			t.Run(id.Label(), func(t *testing.T) {
				t.Parallel()
				playFullMatch(t, srv, log, h, id, group)
			})
		}
	})
	if t.Failed() {
		t.Fatalf("before the next search\n%s", warnings(log, h.Log.Text()))
	}

	// The menu: each lobby client is taken out of the match lobby (53003) and told its result (24304).
	for _, seat := range seats {
		if _, err := awaitAll(seat.client, fullHomeWait, 53003, 24304); err != nil {
			t.Errorf("%s's lobby client after the match: %v", seat.name, err)
		}
	}
	h.Server.LockState()
	left := len(h.Server.MatchLobbies)
	h.Server.UnlockState()
	if left != 0 {
		t.Errorf("%d players are still in a match lobby after the matches", left)
	}
	if t.Failed() {
		t.Fatalf("before the next search\n%s", warnings(log, h.Log.Text()))
	}

	// The next search: the same accounts, back on the menu, are sent to new matches.
	next := searchAndPop(t, h, seats, count)
	for id := range next {
		if _, again := first[id]; again {
			t.Errorf("the next search was sent to the old %s", id.Label())
		}
	}
	for _, seat := range seats {
		seat.halt()
		seat.game.conn.Close()
	}
	t.Logf("the next search popped %d matches", len(next))

	lines := warnings(log, h.Log.Text())
	t.Logf("warnings:\n%s", lines)
	if strings.Contains(strings.ToLower(lines), "panic") {
		t.Errorf("a part of the server panicked:\n%s", lines)
	}
}

// fullServers starts a real game server and a lobby over it with the real matchmaker on the full-match run's map.
func fullServers(t *testing.T, settings lobby.Settings) (setup, *server.Server, *lobbytest.Harness, *lineLog) {
	t.Helper()
	s := load(t)
	runs := hostedRuns(t, s)
	at := slices.IndexFunc(runs, func(h hosted) bool { return h.name == fullRun })
	if at < 0 {
		t.Fatalf("no run named %q", fullRun)
	}
	spec := runs[at].spec
	mode := spec.ModeGUID
	s.deps.Collision.WorldFor(spec.MapGUID, fullRun, true, &mode)

	data := testutil.DataDir(t)
	rules, err := matchmaker.LoadRules(filepath.Join(data, "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	log := &lineLog{}
	deps := *s.deps
	deps.Log = log
	deps.Messages = s.codec
	srv := server.New(server.Config{Messages: s.codec, Log: log, NewMatch: match.NewFactory(&deps).NewMatch, ClockSteering: true,
		WarmUp: func() {
			deps.Graphs.DecodeAll()
			statescript.PrepareSites(deps.Graphs)
			driver.PrepareGraphs(deps.Graphs, deps.Encoder)
		}, Traces: os.Getenv("OPENWATCH_TRACES")})
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Stop) // after the harness's own cleanup: the lobby's last calls still find the game server

	var mm *matchmaker.Matchmaker
	h := lobbytest.NewOver(t, lobbytest.Options{DataDir: data, Host: srv, Settings: settings, Register: func(l *lobby.Server) {
		forced := spec.MapGUID
		if fullRotate {
			forced = 0
		}
		mm = matchmaker.New(l.MatchEnv(), s.deps.Maps, rules, matchmaker.Settings{ForcedMap: forced, FoundSeconds: matchmaker.FoundSeconds})
		l.Matchmaker = mm
		handlers.Register(l, mm)
	}})
	go app.WatchGame(t.Context(), h.Server, mm, srv.Events(), log)
	return s, srv, h, log
}

// newFullSeat is the seat of the i-th account of a run, logged in on client c: its role and hero, and the address its game sends from.
func newFullSeat(t *testing.T, s setup, h *lobbytest.Harness, name string, c *lobbytest.Client, i int) *fullSeat {
	t.Helper()
	roles := []int{2, 2, 1, 1, 3, 3}
	role := roles[i%len(roles)]
	heroName := fullHeroes[role][i%len(fullHeroes[role])]
	hero, ok := s.deps.Heroes.Find(heroName)
	if !ok {
		t.Fatalf("no hero %s", heroName)
	}
	account, err := h.Registry.Get(name)
	if err != nil {
		t.Fatal(err)
	}
	return &fullSeat{name: name, account: account.ID, role: role, hero: hero.GUID, client: c, index: i % fullSeats, source: net.IPv4(127, 0, byte(1+i/fullSeats), 1)}
}

// playFullMatch plays one match's games from their connection to their FIN.
func playFullMatch(t *testing.T, srv *server.Server, log *lineLog, h *lobbytest.Harness, id gamehost.MatchID, seats []*fullSeat) {
	defer func() {
		for _, seat := range seats {
			seat.halt()
		}
	}()
	fight := func(on bool) {
		for _, seat := range seats {
			seat.setFight(t, on)
		}
	}

	ctx := t.Context()
	setPhase := func(seconds float64) {
		if _, err := srv.SetRemainingTime(ctx, seats[0].account, seconds); err != nil {
			t.Logf("the phase time is not set to %g: %v", seconds, err)
		}
	}
	// The setup is cut short once, then the round is kept long, so that the fight happens inside it.
	time.Sleep(10 * time.Second)
	setPhase(1)
	for began := time.Now(); time.Since(began) < fullWarmup-10*time.Second; time.Sleep(5 * time.Second) {
		setPhase(3600)
	}
	judgeTeams(t, ctx, srv, id, seats)

	// The fight: all twelve stand together, fire and use their abilities, and each sees the eleven others.
	fight(true)
	saw := map[string]map[uint64]bool{}
	for began, round := time.Now(), 0; time.Since(began) < fullFight; time.Sleep(5 * time.Second) {
		if !fullSpread || round%6 == 0 {
			gather(t, ctx, srv, seats)
		}
		round++
		setPhase(3600)
		noteBodies(t, ctx, srv, id, seats, saw)
	}
	fight(false)
	for _, seat := range seats {
		seen := len(saw[seat.name])
		if seen != len(seats)-1 {
			t.Errorf("%s's game saw %d other players' bodies move, want %d", seat.name, seen, len(seats)-1)
		}
	}
	deaths := 0
	for _, seat := range seats {
		deaths += seat.status(t).Deaths
	}
	if deaths == 0 {
		t.Errorf("no game was told of a death: the fight did not happen")
	}
	t.Logf("the fight: %d deaths told", deaths)

	// The end: the mode graph's own phases, each cut short, until every game was sent home.
	scanned := 0
	homeBy := time.Now().Add(fullEndCap)
	for !allHome(t, seats) {
		if time.Now().After(homeBy) {
			if fullEndLeaves {
				t.Logf("the match has not ended in %v: its games leave", fullEndCap)
				for _, seat := range seats {
					seat.halt()
					if err := seat.leaveGame(); err != nil {
						t.Errorf("%s: %v", seat.name, err)
					}
					seat.left = true
				}
				return
			}
			t.Fatalf("the match did not end in %v; home: %v\n%s", fullEndCap, homeNames(t, seats), warnings(log, h.Log.Text()))
		}
		time.Sleep(2 * time.Second)
		scanned = pickAgain(t, log, seats, scanned)
		setPhase(1)
	}
	for _, seat := range seats {
		seat.halt()
	}
	if !logHas(log, id.Label(), "the end of the match has been played") {
		t.Errorf("the games went home before the end of the match was played")
	}
	for _, seat := range seats {
		status := seat.status(t)
		if status.ReadErr != "" {
			t.Errorf("%s's game could not read a frame: %s", seat.name, status.ReadErr)
		}
		if !status.Placed {
			t.Errorf("%s's game never had a body", seat.name)
		}
		if err := seat.leaveGame(); err != nil {
			t.Errorf("%s: %v", seat.name, err)
		}
	}
	t.Log("every game was sent home and left")
}

// searchAndPop has every seat search Quick Play, waits for the pop in the order the client needs it (44202, then "Game Found!"
// with 53000 and 53003, then 20600), and connects each seat's game with what its 20600 says. It answers the matches they were sent
// to, each with its seats, which must be count matches of twelve.
func searchAndPop(t *testing.T, h *lobbytest.Harness, seats []*fullSeat, count int) map[gamehost.MatchID][]*fullSeat {
	t.Helper()
	testCodec(t)
	roleQueue := h.Server.Content.Arcade.HasRoles(guidname.CardQuickPlay)
	for _, seat := range seats {
		seat.client.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(guidname.CardQuickPlay)})
		if roleQueue {
			seat.client.Send(jamgroups.Matchmake, 44103, jamcodec.Message{"+0x78": []any{uint64(seat.role)}})
		}
	}
	matches := map[gamehost.MatchID][]*fullSeat{}
	conns := map[uint64]bool{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, seat := range seats {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := awaitAll(seat.client, fullPopWait, 44201, 44202, 53000, 53003, 20600)
			if err != nil {
				t.Errorf("%s's search: %v", seat.name, err)
				return
			}
			if !inOrder(got, 44202, 53000, 53003, 20600) {
				t.Errorf("%s got the pop out of order: %v", seat.name, idsOf(got))
			}
			handoff, host, port, err := handoffOf(got[len(got)-1])
			if err != nil {
				t.Errorf("%s's 20600: %v", seat.name, err)
				return
			}
			if err := seat.connect(t, host, port, handoff); err != nil {
				t.Errorf("%s connects: %v", seat.name, err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if conns[handoff.Conn] {
				t.Errorf("%s's connection %d is another game's", seat.name, handoff.Conn)
			}
			conns[handoff.Conn] = true
			matches[handoff.Match] = append(matches[handoff.Match], seat)
		}()
	}
	wg.Wait()
	if t.Failed() {
		t.Fatalf("the search failed\n%s", h.Log.Text())
	}
	if len(matches) != count {
		t.Errorf("%d matches, want %d", len(matches), count)
	}
	for id, group := range matches {
		if len(group) != fullSeats {
			t.Errorf("%s has %d players, want %d", id.Label(), len(group), fullSeats)
		}
	}
	return matches
}

// connectGame dials the address of the seat's 20600 and does what a client does there: the handshake, the map loaded, the pick.
func connectGame(t *testing.T, seat *fullSeat, host string, port int, handoff gamehost.Handoff) (*loadGame, error) {
	inner, err := newGame(seat.name, seat.account, 0, testCodec(t), handoff)
	if err != nil {
		return nil, err
	}
	conn, err := net.DialUDP("udp4", &net.UDPAddr{IP: seat.source}, &net.UDPAddr{IP: net.ParseIP(host), Port: port})
	if err != nil {
		return nil, fmt.Errorf("dialling %s:%d: %w", host, port, err)
	}
	t.Cleanup(func() { conn.Close() })
	// its commands lead by its round trip, as a client's do
	lead := 1 + uint32(seat.link.ping/(16*time.Millisecond))
	g := &loadGame{game: inner, conn: conn, rng: rand.New(rand.NewSource(int64(seat.account))), lead: lead, parse: true, opts: seat.link}
	if err := g.handshake(); err != nil {
		return nil, err
	}
	if err := g.queue(messages.MapLoadedID, jamcodec.Message{}); err != nil {
		return nil, err
	}
	if err := g.queue(messages.GameMessageID, pickMessage(seat.hero)); err != nil {
		return nil, err
	}
	g.sending = true
	return g, nil
}

var fullCodec struct {
	once  sync.Once
	codec *messages.Codec
	err   error
}

// testCodec is the games' message codec, read once.
func testCodec(t *testing.T) *messages.Codec {
	t.Helper()
	fullCodec.once.Do(func() { fullCodec.codec, fullCodec.err = messages.Load(testutil.DataDir(t)) })
	if fullCodec.err != nil {
		t.Fatal(fullCodec.err)
	}
	return fullCodec.codec
}

// pickMessage is the hero select's pick (21616), as the client's screen sends it.
func pickMessage(hero uint64) jamcodec.Message {
	return jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": uint32(0)}, "+0x80": heroselect.PickBag(hero), "+0xA8": uint64(guidname.MessagePickHero), "+0xB0": 0,
	}
}

// awaitAll reads the client's messages until each of these ids has come at least once, and answers everything it read. The last
// message read is the last of the ids to come. A message the client's schemas cannot read fails it.
func awaitAll(c *lobbytest.Client, wait time.Duration, ids ...uint32) ([]lobbytest.Received, error) {
	missing := slices.Clone(ids)
	var got []lobbytest.Received
	end := time.Now().Add(wait)
	for len(missing) > 0 {
		left := time.Until(end)
		if left <= 0 {
			return got, fmt.Errorf("still no %v after %v", missing, wait)
		}
		m, ok := c.Next(left)
		if !ok {
			return got, fmt.Errorf("still no %v: the wait ended or the connection closed", missing)
		}
		if m.Err != nil {
			return got, fmt.Errorf("a message the client cannot read: %w", m.Err)
		}
		got = append(got, m)
		missing = slices.DeleteFunc(missing, func(id uint32) bool { return id == m.ID })
	}
	return got, nil
}

func idsOf(got []lobbytest.Received) []uint32 {
	out := make([]uint32, len(got))
	for i, m := range got {
		out[i] = m.ID
	}
	return out
}

// inOrder says whether each of the ids first came after the one before it.
func inOrder(got []lobbytest.Received, ids ...uint32) bool {
	seen := idsOf(got)
	for _, id := range ids { // in sequence: a seat that left its last match still has that match's end before these
		at := slices.Index(seen, id)
		if at < 0 {
			return false
		}
		seen = seen[at+1:]
	}
	return true
}

// handoffOf reads a 20600 as the client does: the host text at +0x2E, the port at +0x2C, the connection at +0x28, the client's key
// at +0xAE and the server's at +0xCE. +0x78 must be false: true says the struct is scrambled.
func handoffOf(m lobbytest.Received) (gamehost.Handoff, string, int, error) {
	if m.ID != 20600 {
		return gamehost.Handoff{}, "", 0, fmt.Errorf("the last message is %d", m.ID)
	}
	if scrambled, _ := m.Value["+0x78"].(bool); scrambled {
		return gamehost.Handoff{}, "", 0, fmt.Errorf("+0x78 says the struct is scrambled")
	}
	v := jamcodec.MessageAt(m.Value, "+0x80")
	id := jamcodec.MessageAt(v, "+0x0")
	h := gamehost.Handoff{
		Conn:  jamcodec.UintAt(v, "+0x28"),
		Match: gamehost.MatchID{int64(jamcodec.UintAt(id, "+0x0")), int64(jamcodec.UintAt(id, "+0x8"))},
	}
	if err := bytesInto(h.KeyIn[:], jamcodec.ListAt(v, "+0xAE")); err != nil {
		return h, "", 0, fmt.Errorf("the client's key: %w", err)
	}
	if err := bytesInto(h.KeyOut[:], jamcodec.ListAt(v, "+0xCE")); err != nil {
		return h, "", 0, fmt.Errorf("the server's key: %w", err)
	}
	address := make([]byte, 64)
	if err := bytesInto(address, jamcodec.ListAt(v, "+0x2E")); err != nil {
		return h, "", 0, fmt.Errorf("the host: %w", err)
	}
	host, _, _ := strings.Cut(string(address), "\x00")
	return h, host, int(jamcodec.UintAt(v, "+0x2C")), nil
}

func bytesInto(to []byte, list []any) error {
	if len(list) != len(to) {
		return fmt.Errorf("%d bytes, want %d", len(list), len(to))
	}
	for i, v := range list {
		b, ok := jamcodec.Uint(v)
		if !ok || b > 255 {
			return fmt.Errorf("byte %d is %v", i, v)
		}
		to[i] = byte(b)
	}
	return nil
}

// snapshotOf is the match as the host shows it.
func snapshotOf(t *testing.T, ctx context.Context, srv *server.Server, id gamehost.MatchID) (gamehost.MatchSnapshot, bool) {
	t.Helper()
	all, err := srv.Snapshot(ctx)
	if err != nil {
		t.Errorf("the snapshot: %v", err)
		return gamehost.MatchSnapshot{}, false
	}
	at := slices.IndexFunc(all, func(m gamehost.MatchSnapshot) bool { return m.Match == id })
	if at < 0 {
		return gamehost.MatchSnapshot{}, false
	}
	return all[at], true
}

// judgeTeams checks the match the matchmaker made: every seat playing, six on each team, two of each role per team.
func judgeTeams(t *testing.T, ctx context.Context, srv *server.Server, id gamehost.MatchID, seats []*fullSeat) {
	t.Helper()
	snapshot, ok := snapshotOf(t, ctx, srv, id)
	if !ok {
		t.Fatalf("the host does not show match %v", id)
	}
	teams := map[int]int{}
	for _, p := range snapshot.Players {
		teams[p.Team]++
		if p.State != "playing" {
			t.Errorf("%s is %s after the warm-up, not playing", p.Name, p.State)
		}
	}
	if len(snapshot.Players) != len(seats) || len(teams) != 2 {
		t.Errorf("the match has %d players on teams %v, want %d on two teams", len(snapshot.Players), teams, len(seats))
	}
	for team, n := range teams {
		if n != len(seats)/2 {
			t.Errorf("team %d has %d players", team, n)
		}
	}
	lineup, err := srv.Lineup(ctx, id)
	if err != nil {
		t.Errorf("the lineup: %v", err)
		return
	}
	perRole := map[[2]int]int{}
	for _, e := range lineup {
		perRole[[2]int{e.Team, e.Role}]++
	}
	for key, n := range perRole {
		if n != 2 {
			t.Errorf("team %d has %d players of role %d, want 2: %v", key[0], n, key[1], perRole)
		}
	}
}

// gather brings every body to the first game's and fills the ultimates, as the load run does.
func gather(t *testing.T, ctx context.Context, srv *server.Server, seats []*fullSeat) {
	t.Helper()
	status := seats[0].status(t)
	place, placed := status.Place, status.Placed
	if !placed {
		t.Errorf("%s's game does not know where its body is", seats[0].name)
		return
	}
	for i, seat := range seats {
		at := [3]float64{place[0] + float64(i%4)*1.5, place[1] + 0.2, place[2] + float64(i/4)*1.5}
		if fullSpread {
			at = [3]float64{place[0] + float64(i%4)*5 - 7.5, place[1] + 0.5, place[2] + float64(i/4)*5 - 5}
			if err := srv.Teleport(ctx, seat.account, at); err != nil && !errors.Is(err, gamehost.ErrDead) {
				t.Errorf("%s is not put in the fight: %v", seat.name, err)
			}
			continue
		}
		if err := srv.Teleport(ctx, seat.account, at); err != nil && !errors.Is(err, gamehost.ErrDead) {
			t.Errorf("%s is not gathered: %v", seat.name, err)
		}
		if _, err := srv.FillUltimate(ctx, seat.account, 1); err != nil && !errors.Is(err, gamehost.ErrDead) {
			t.Errorf("%s's ultimate is not filled: %v", seat.name, err)
		}
	}
}

// noteBodies adds, for each game, the other players whose body it has seen move: a movement record of the entity the host names.
func noteBodies(t *testing.T, ctx context.Context, srv *server.Server, id gamehost.MatchID, seats []*fullSeat, saw map[string]map[uint64]bool) {
	t.Helper()
	snapshot, ok := snapshotOf(t, ctx, srv, id)
	if !ok {
		return
	}
	for _, seat := range seats {
		if saw[seat.name] == nil {
			saw[seat.name] = map[uint64]bool{}
		}
		var others []uint32
		accounts := map[uint32]uint64{}
		for _, b := range snapshot.Bodies {
			if b.Kind == gamehost.BodyPlayer && b.Account != seat.account {
				others = append(others, b.Entity)
				accounts[b.Entity] = b.Account
			}
		}
		for _, entity := range seat.moved(t, others) {
			saw[seat.name][accounts[entity]] = true
		}
	}
}

// sentHome says whether the game was told to go back to the menu (20304).
func (g *loadGame) sentHome() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.ContainsFunc(g.Told, func(m servertest.Told) bool { return m.ID == messages.LeaveGameID })
}

func allHome(t *testing.T, seats []*fullSeat) bool {
	return !slices.ContainsFunc(seats, func(seat *fullSeat) bool { return !seat.status(t).Home })
}

func homeNames(t *testing.T, seats []*fullSeat) []string {
	var out []string
	for _, seat := range seats {
		if seat.status(t).Home {
			out = append(out, seat.name)
		}
	}
	return out
}

// leave is the game's FIN, and the server's FIN|ACK.
func (g *loadGame) leave() error {
	fin, err := g.datagram(link.FIN|link.ACK, link.KindControl, nil)
	if err != nil {
		return err
	}
	if _, err := g.conn.Write(fin); err != nil {
		return err
	}
	buf := make([]byte, 64<<10)
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
		g.conn.SetReadDeadline(end)
		n, err := g.conn.Read(buf)
		if err != nil {
			break
		}
		if p, ok := g.cipher.Open(buf[:n]); ok && p.Flags&(link.FIN|link.ACK) == link.FIN|link.ACK {
			return nil
		}
	}
	return fmt.Errorf("no FIN|ACK to the game's FIN")
}

// pickAgain tells the seats whose pawn dropped at a round's reset to pick again, as the stock client does on the screen that opens
// (playToEnd). It answers how many of the log's lines it has read.
func pickAgain(t *testing.T, log *lineLog, seats []*fullSeat, scanned int) int {
	log.mu.Lock()
	lines := log.lines[scanned:] // the log only grows; asking a far game under its lock would hold up the server's logging
	log.mu.Unlock()
	for _, line := range lines {
		if strings.Contains(line, "is gone: the controller's StateHero ended") {
			for _, seat := range seats {
				if strings.Contains(line, ": "+seat.name+"'s pawn ") {
					seat.pickSoon(t)
				}
			}
		}
	}
	return scanned + len(lines)
}

// logHas says whether a line of the log holds both texts.
func logHas(log *lineLog, one, other string) bool {
	log.mu.Lock()
	defer log.mu.Unlock()
	return slices.ContainsFunc(log.lines, func(line string) bool { return strings.Contains(line, one) && strings.Contains(line, other) })
}

// warnings are the server's and the lobby's distinct warning lines, each with how often it came, at most 40.
func warnings(log *lineLog, lobbyLog string) string {
	counts := map[string]int{}
	var order []string
	add := func(line string) {
		if !strings.HasPrefix(line, "! ") {
			return
		}
		if counts[line] == 0 {
			order = append(order, line)
		}
		counts[line]++
	}
	log.mu.Lock()
	for _, line := range log.lines {
		add(line)
	}
	log.mu.Unlock()
	for line := range strings.SplitSeq(lobbyLog, "\n") {
		add(line)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d distinct warnings\n", len(order))
	for _, line := range order[:min(len(order), 40)] {
		fmt.Fprintf(&b, "%5d %s\n", counts[line], line)
	}
	return b.String()
}
