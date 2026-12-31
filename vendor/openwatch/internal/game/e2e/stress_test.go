// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"os"
	"runtime"
	"runtime/pprof"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamframe"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lobbytest"
)

// A crowd of accounts on one real lobby and game server, on real sockets and in real time, timed from the clients' side. Each step
// prints a line that starts with STRESS. One more client asks all the time, so each line also says what a player who is doing nothing
// special feels during that step.
//
//	lobby all log in at once with new profiles, sit on the menu, ping, chat at once, search and cancel at once, all drop and return at once
//	game as many full matches as the crowd fills through the queue, with a link of a ping, jitter and loss; the rest stay in the queue
//	churn full matches again; in the middle one player of each match drops without a goodbye, returns to the lobby and searches
//	practice each account in a Practice Range of its own, as far as the server takes them
//	ai each account alone in a Play vs AI match, whose other seats are bots, as far as the server takes them
//
// Afterwards everyone leaves, and the goroutines must be back to what they were before the crowd came.
//
// Each account plays as a person does (stressHuman), on a link of its own (stressLinkOf), in a queue that rotates its maps, with heroes of
// every kind, some of them swapping (stressSwaps). OPENWATCH_STRESS_PLAYERS=scripted is the load run's players instead: gathered on one
// spot, full ultimates, one map, all the abilities in turn, the worst fight there is, and what the earlier numbers were taken with.
//
// It runs only with OPENWATCH_STRESS set to the number of accounts and needs the install. The games run in a process of their own
// (stress_far_test.go), so that the server's numbers are its own; OPENWATCH_STRESS_CLIENTS=here keeps them in the server's. The lobby
// clients stay in the server's process, and it cannot see real links or real clients. OPENWATCH_STRESS_PHASES picks the phases (all of
// them unset), OPENWATCH_STRESS_LINK is one link for all the games, its ping in ms, jitter in ms and loss, OPENWATCH_STRESS_FIGHT the seconds
// of a match's fight (120 unset, scripted 30), OPENWATCH_STRESS_HEAP a file for
// the heap in the middle of the churn's fight, OPENWATCH_STRESS_RUN the run they play (King's Row's hybrid unset), and
// OPENWATCH_STRESS_HEROES=makers has them pick the heroes that make turrets, pets and barriers.
//
//	OPENWATCH_STRESS=50 go test ./internal/game/e2e -run '^TestStressCrowd$' -v -timeout 30m

// stressMakers are the heroes of each role that keep the most entities and graphs running.
var stressMakers = map[int][]string{
	1: {"Torbjörn", "Bastion", "Symmetra", "Junkrat"},
	2: {"D.Va", "Orisa", "Sigma", "Wrecking Ball"},
	3: {"Baptiste", "Brigitte", "Zenyatta", "Mercy"},
}

const (
	stressAICard     = guidname.CardPlayVsAIAILevel3 // the hard Play vs AI card
	stressSoloWait   = 30 * time.Second              // how long an account waits for a match of its own before it counts as not taken
	stressSoloPlay   = time.Minute
	stressAnswerWait = time.Minute
	stressPingEvery  = 20 * time.Millisecond
	stressAskEvery   = 100 * time.Millisecond
	stressChatLines  = 5
	stressSearches   = 5
)

// stressTimes are the times of one thing asked many times.
type stressTimes struct {
	mu  sync.Mutex
	got []time.Duration
}

func (m *stressTimes) add(d time.Duration) {
	m.mu.Lock()
	m.got = append(m.got, d)
	m.mu.Unlock()
}

// take answers the times so far, as a line, and forgets them.
func (m *stressTimes) take() string {
	m.mu.Lock()
	got := m.got
	m.got = nil
	m.mu.Unlock()
	if len(got) == 0 {
		return "none"
	}
	slices.Sort(got)
	at := func(share float64) float64 {
		return float64(got[int(share*float64(len(got)-1))].Microseconds()) / 1000
	}
	return fmt.Sprintf("n=%d p50=%.1f p90=%.1f p99=%.1f max=%.1f ms", len(got), at(.5), at(.9), at(.99), at(1))
}

// stressUser is one account's lobby client, whose messages a goroutine takes as they come, as a game does.
type stressUser struct {
	name   string
	c      *lobbytest.Client
	mu     sync.Mutex
	counts map[uint32]int
	waits  []stressWait
	stop   chan struct{}
	done   chan struct{}
	broken error // the first message its schemas could not read
}

type stressWait struct {
	id    uint32
	count int
	came  chan struct{}
}

// pump takes the client's messages until quiet or until the connection ends.
func (u *stressUser) pump() {
	u.stop, u.done = make(chan struct{}), make(chan struct{})
	u.counts, u.waits, u.broken = map[uint32]int{}, nil, nil
	go func() {
		defer close(u.done)
		const wait = 50 * time.Millisecond
		for {
			select {
			case <-u.stop:
				return
			default:
			}
			asked := time.Now()
			m, ok := u.c.Next(wait)
			if !ok {
				if time.Since(asked) < wait {
					return // the connection ended
				}
				continue
			}
			u.mu.Lock()
			if m.Err != nil && u.broken == nil {
				u.broken = m.Err
			}
			u.counts[m.ID]++
			u.waits = slices.DeleteFunc(u.waits, func(w stressWait) bool {
				if w.id != m.ID || u.counts[m.ID] < w.count {
					return false
				}
				close(w.came)
				return true
			})
			u.mu.Unlock()
		}
	}()
}

// quiet ends the pump: the next reader of the client gets what comes from here on.
func (u *stressUser) quiet() {
	close(u.stop)
	<-u.done
}

// more is what comes when more messages of this id have come than now, by how many.
func (u *stressUser) more(id uint32, how int) <-chan struct{} {
	came := make(chan struct{})
	u.mu.Lock()
	u.waits = append(u.waits, stressWait{id: id, count: u.counts[id] + how, came: came})
	u.mu.Unlock()
	return came
}

// ask sends and waits for the next message of this id.
func (u *stressUser) ask(id uint32, send func()) (time.Duration, error) {
	came := u.more(id, 1)
	began := time.Now()
	send()
	select {
	case <-came:
		return time.Since(began), nil
	case <-time.After(stressAnswerWait):
		return 0, fmt.Errorf("%s: no %d after %v", u.name, id, stressAnswerWait)
	}
}

// cancelSearch leaves the queue and answers how long it took. The client drops its own entry, so nothing comes for the one who cancels: the
// session answers a ping after the handler before it.
func (u *stressUser) cancelSearch(key jamcodec.Message) time.Duration {
	began := time.Now()
	u.c.Send(jamgroups.Matchmake, 44102, jamcodec.Message{"+0x78": key})
	u.c.SendControl([]byte{jamframe.ControlWire, jamframe.Ping})
	u.c.ControlReply()
	return time.Since(began)
}

// login logs the account in on a new connection and waits for the last of the login's messages.
func (u *stressUser) login(h *lobbytest.Harness, handshakes, whole *stressTimes) error {
	began := time.Now()
	u.c = h.Login(u.name)
	handshakes.add(time.Since(began))
	if _, err := awaitAll(u.c, stressAnswerWait, 20500, 20502, 20505, 20402); err != nil {
		return fmt.Errorf("%s's login: %w", u.name, err)
	}
	whole.add(time.Since(began))
	u.pump()
	return nil
}

// stressAll runs one thing for each user at once and fails the test for each error.
func stressAll(t *testing.T, users []*stressUser, run func(u *stressUser) error) {
	t.Helper()
	var wg sync.WaitGroup
	for _, u := range users {
		wg.Go(func() {
			if err := run(u); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

// stressWatch is the player who only asks: a ping (the session's own goroutine and the connection) and a question that needs the state
// lock all handlers share. Both run through every step.
type stressWatch struct {
	stop        chan struct{}
	wg          sync.WaitGroup
	ping, state stressTimes
}

func watchStress(t *testing.T, u *stressUser, general jamcodec.Message) *stressWatch {
	w := &stressWatch{stop: make(chan struct{})}
	each := func(every time.Duration, ask func()) {
		w.wg.Go(func() {
			for {
				select {
				case <-w.stop:
					return
				case <-time.After(every):
					ask()
				}
			}
		})
	}
	each(stressPingEvery, func() {
		began := time.Now()
		u.c.SendControl([]byte{jamframe.ControlWire, jamframe.Ping})
		u.c.ControlReply()
		w.ping.add(time.Since(began))
	})
	each(stressAskEvery, func() {
		took, err := u.ask(20401, func() { u.c.Send(jamgroups.ChatOut, 21701, jamcodec.Message{"+0x78": general}) })
		if err != nil {
			t.Error(err)
			return
		}
		w.state.add(took)
	})
	return w
}

// stressState is the process and the lobby right now.
func stressState(h *lobbytest.Harness) string {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return fmt.Sprintf("%d sessions, %d goroutines, heap %d MB of %d MB, %d GCs", len(h.Server.Sessions()), runtime.NumGoroutine(), m.HeapAlloc>>20, m.Sys>>20, m.NumGC)
}

func stressPrint(format string, args ...any) { fmt.Printf("STRESS "+format+"\n", args...) }

func TestStressCrowd(t *testing.T) {
	if os.Getenv("OPENWATCH_STRESS") == "" {
		t.Skip("the crowd runs with OPENWATCH_STRESS set to how many accounts")
	}
	count, err := strconv.Atoi(os.Getenv("OPENWATCH_STRESS"))
	if err != nil || count < 1 || count > 676 {
		t.Fatalf("OPENWATCH_STRESS=%q: a number of accounts from 1 to 676", os.Getenv("OPENWATCH_STRESS"))
	}
	phases := os.Getenv("OPENWATCH_STRESS_PHASES")
	if phases == "" {
		phases = "lobby,game,churn,practice,ai"
	}
	phase := func(name string) bool { return slices.Contains(strings.Split(phases, ","), name) }

	if run := os.Getenv("OPENWATCH_STRESS_RUN"); run != "" {
		fullRun = run
	}
	if os.Getenv("OPENWATCH_STRESS_HEROES") == "makers" {
		fullHeroes = stressMakers
	}
	human := os.Getenv("OPENWATCH_STRESS_PLAYERS") != "scripted"
	if human {
		fullRotate, fullSpread, fullFight = true, true, 2*time.Minute
		fullEndCap, fullEndLeaves = 2*time.Minute, true
		if os.Getenv("OPENWATCH_STRESS_HEROES") == "" {
			for role, heroes := range stressMakers {
				fullHeroes[role] = append(slices.Clone(fullHeroes[role]), heroes...)
			}
		}
	}
	if seconds, err := strconv.Atoi(os.Getenv("OPENWATCH_STRESS_FIGHT")); err == nil {
		fullFight = time.Duration(seconds) * time.Second
	}

	var far *farGames
	if os.Getenv("OPENWATCH_STRESS_CLIENTS") != "here" {
		far = startFarGames(t)
	}

	// All the accounts come from this machine's one address; a server's players come from theirs.
	s, srv, h, log := fullServers(t, lobby.Settings{HandshakesPerAddress: count + 1})
	general := h.Server.Social.General
	runtime.GC()
	bare := runtime.NumGoroutine()
	stressPrint("start: %s", stressState(h))

	users := make([]*stressUser, count)
	for i := range users {
		users[i] = &stressUser{name: "Player" + string(rune('A'+i/26)) + string(rune('A'+i%26))}
	}
	watcher := &stressUser{name: "Watcher"}
	var handshakes, logins stressTimes
	if err := watcher.login(h, &handshakes, &logins); err != nil {
		t.Fatal(err)
	}
	handshakes.take()
	logins.take()
	watch := watchStress(t, watcher, general)

	step := func(name string, run func() string) {
		watch.ping.take()
		watch.state.take()
		began := time.Now()
		said := run()
		stressPrint("%s: took %v; %s", name, time.Since(began).Round(time.Millisecond), said)
		stressPrint("  the watcher's ping %s", watch.ping.take())
		stressPrint("  the watcher's question %s", watch.state.take())
		stressPrint("  %s", stressState(h))
	}
	logAllIn := func(name string) {
		step(name, func() string {
			stressAll(t, users, func(u *stressUser) error { return u.login(h, &handshakes, &logins) })
			if t.Failed() {
				t.Fatalf("%s failed\n%s", name, warnings(log, h.Log.Text()))
			}
			return "the handshake " + handshakes.take() + "; the whole login " + logins.take()
		})
	}

	logAllIn("all log in at once, new profiles")
	if phase("lobby") {
		stressLobby(t, h, users, general, step, func() { logAllIn("all return at once") })
	}
	if phase("game") || phase("churn") {
		seats := make([]*fullSeat, count/fullSeats*fullSeats)
		spare := users[len(seats):]
		for i := range seats {
			users[i].quiet()
			seats[i] = newFullSeat(t, s, h, users[i].name, users[i].c, i)
			seats[i].far = far
			seats[i].link = stressLinkOf(t, i)
			if human {
				seats[i].human = i + 1
				seats[i].script = newStressHuman(i).play
			}
		}
		if phase("game") {
			stop := make(chan struct{})
			var swaps sync.WaitGroup
			if human {
				swaps.Go(func() { stressSwaps(t.Context(), srv, s, seats, stop) })
			}
			stressGame(t, srv, log, h, seats, spare, step)
			close(stop)
			swaps.Wait()
		}
		if phase("churn") {
			stressChurn(t, srv, h, seats, spare, step)
		}
		for i, seat := range seats {
			users[i].c = seat.client
			users[i].pump()
		}
	}

	practice := jamcodec.Message{"+0x78": uint64(2), "+0xA8": uint64(4)}
	if phase("practice") {
		stressSolo(t, s, srv, h, far, users, "Practice Range", step, func(u *stressUser) { u.c.Send(jamgroups.GameRequest, 24000, practice) }, nil)
	}
	if phase("ai") {
		key := lobbytest.QueueKey(stressAICard)
		stressSolo(t, s, srv, h, far, users, "Play vs AI", step, func(u *stressUser) {
			u.c.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": key})
		}, func(u *stressUser) { u.cancelSearch(key) })
	}

	close(watch.stop)
	watch.wg.Wait()
	for _, u := range append(users, watcher) {
		u.quiet()
		u.c.Close()
	}
	stressEmpty(t, srv, h, bare)

	lines := warnings(log, h.Log.Text())
	fmt.Printf("warnings:\n%s\n", lines)
	if strings.Contains(strings.ToLower(lines), "panic") {
		t.Errorf("a part of the server panicked")
	}
}

// stressLobby is the lobby phase. The users are logged in, each with a pump.
func stressLobby(t *testing.T, h *lobbytest.Harness, users []*stressUser, general jamcodec.Message, step func(string, func() string), logAllIn func()) {
	step("the menu, nothing asked, past the login's timers", func() string {
		time.Sleep(15 * time.Second)
		return "idle"
	})
	step("all ping 20 times a second", func() string {
		var times stressTimes
		stressAll(t, users, func(u *stressUser) error {
			for range 100 {
				began := time.Now()
				u.c.SendControl([]byte{jamframe.ControlWire, jamframe.Ping})
				u.c.ControlReply()
				times.add(time.Since(began))
				time.Sleep(50 * time.Millisecond)
			}
			return nil
		})
		return times.take()
	})
	step("all chat at once", func() string {
		// Everyone is in General: each wave is one line from each to each. The watcher's copies come too.
		var times stressTimes
		for range stressChatLines {
			waits := make([]<-chan struct{}, len(users))
			for i, u := range users {
				waits[i] = u.more(20400, len(users))
			}
			began := time.Now()
			for _, u := range users {
				u.c.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": general, "+0x90": "the same line from everyone in the channel", "+0xB8": uint64(0)})
			}
			for i, came := range waits {
				select {
				case <-came:
					times.add(time.Since(began))
				case <-time.After(stressAnswerWait):
					t.Errorf("%s did not get the wave of chat lines", users[i].name)
				}
			}
			time.Sleep(2 * time.Second) // the chat bound of 10 lines in 10 s
		}
		return "the whole wave reached each player: " + times.take()
	})
	step("all search and cancel at once", func() string {
		// One role only: the queue never pops, as a team needs all three, and it holds the crowd while they cancel.
		var joins, lefts stressTimes
		key := lobbytest.QueueKey(guidname.CardQuickPlay)
		for range stressSearches {
			stressAll(t, users, func(u *stressUser) error {
				took, err := u.ask(44201, func() { u.c.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": key}) })
				if err != nil {
					return err
				}
				joins.add(took)
				u.c.Send(jamgroups.Matchmake, 44103, jamcodec.Message{"+0x78": []any{uint64(1)}})
				return nil
			})
			time.Sleep(time.Second)
			stressAll(t, users, func(u *stressUser) error {
				lefts.add(u.cancelSearch(key))
				return nil
			})
		}
		return "joined " + joins.take() + "; left " + lefts.take()
	})
	step("all drop at once", func() string {
		stressAll(t, users, func(u *stressUser) error {
			u.quiet() // up to its pump's wait: all together, or the test's own waits are what this step times
			u.c.Close()
			return nil
		})
		for len(h.Server.Sessions()) > 1 {
			time.Sleep(5 * time.Millisecond)
		}
		return "the sessions are gone"
	})
	logAllIn()
	for _, u := range users {
		u.mu.Lock()
		broken := u.broken
		u.mu.Unlock()
		if broken != nil {
			t.Errorf("%s got a message its schemas cannot read: %v", u.name, broken)
		}
	}
}

// stressLinkOf is the link of the i-th account's game: the one OPENWATCH_STRESS_LINK says, or a draw of its own from what players have. Most
// are on a near server on a good line; some are far, some lose datagrams, and some are on Wi-Fi, whose link stalls now and then.
func stressLinkOf(t *testing.T, i int) loadOptions {
	said := os.Getenv("OPENWATCH_STRESS_LINK")
	if said == "" {
		rng := rand.New(rand.NewSource(int64(i) + 1))
		link := loadOptions{}
		switch at := rng.Float64(); {
		case at < .6:
			link.ping = time.Duration(15+rng.Intn(25)) * time.Millisecond
		case at < .9:
			link.ping = time.Duration(40+rng.Intn(40)) * time.Millisecond
		default:
			link.ping = time.Duration(80+rng.Intn(70)) * time.Millisecond
		}
		link.jitter = link.ping/10 + time.Duration(1+rng.Intn(4))*time.Millisecond
		switch at := rng.Float64(); {
		case at < .7:
		case at < .9:
			link.loss = .002
		case at < .98:
			link.loss = .01
		default:
			link.loss = .04
		}
		if rng.Float64() < .15 {
			link.jitter += 15 * time.Millisecond
			link.spike, link.spikeFor = 1.0/(20*62.5), time.Duration(150+rng.Intn(250))*time.Millisecond
		}
		return link
	}
	parts := strings.Split(said, ",")
	if len(parts) != 3 {
		t.Fatalf("OPENWATCH_STRESS_LINK=%q: the ping in ms, the jitter in ms and the loss", said)
	}
	var numbers [3]float64
	for i, part := range parts {
		number, err := strconv.ParseFloat(part, 64)
		if err != nil {
			t.Fatalf("OPENWATCH_STRESS_LINK=%q: %v", said, err)
		}
		numbers[i] = number
	}
	return loadOptions{ping: time.Duration(numbers[0] * float64(time.Millisecond)), jitter: time.Duration(numbers[1] * float64(time.Millisecond)), loss: numbers[2]}
}

// stressHuman plays a game by chance as a person does: walks and strafes, changes its mind every few seconds, looks at someone near with
// an aim that is a little off, fires in bursts, uses an ability every several seconds and the ultimate now and then. One in twenty-four
// has gone to get a drink and does nothing.
type stressHuman struct {
	rng                                                 *rand.Rand
	away, firing                                        bool
	aim                                                 [3]float64
	aimed                                               bool
	nextWalk, nextLook, nextBurst, nextAbility, nextUlt uint32
}

func newStressHuman(i int) *stressHuman {
	rng := rand.New(rand.NewSource(int64(i) + 1000))
	return &stressHuman{rng: rng, away: rng.Intn(24) == 0}
}

func (h *stressHuman) play(g *loadGame, tick uint32, fighting bool) {
	if !fighting || h.away {
		return
	}
	between := func(low, high int) uint32 { return tick + uint32(low+h.rng.Intn(high-low)) }
	if tick >= h.nextWalk {
		g.command.Forward = []int{127, 127, 127, 0, -127}[h.rng.Intn(5)]
		g.command.Right = []int{0, 0, 127, -127}[h.rng.Intn(4)]
		h.nextWalk = between(30, 180)
	}
	own, placed := g.place, g.placed
	if tick >= h.nextLook && placed {
		h.aim, h.aimed = h.someoneNear(g, own)
		h.nextLook = between(40, 150)
	}
	if h.aimed && placed {
		off := func() float64 { return (h.rng.Float64() - .5) * 400 }
		g.command.Yaw = yawTo(own, h.aim) + int(off())
		g.command.Pitch = int(int16(math.Round(math.Atan2(own[1]+1.6-(h.aim[1]+1), max(0.5, math.Hypot(h.aim[0]-own[0], h.aim[2]-own[2])))*32768/math.Pi))) + int(off())
	} else {
		g.command.Yaw += 150
	}
	if len(g.press) > 0 {
		return
	}
	if tick >= h.nextBurst {
		h.firing = !h.firing
		h.nextBurst = between(40, 200)
	}
	switch {
	case tick >= h.nextUlt:
		h.nextUlt = between(1500, 5000)
		if tick > 1500 {
			g.press = []int{ultimate, ultimate}
		}
	case tick >= h.nextAbility:
		h.nextAbility = between(250, 900)
		button := []int{secondary, shift, ability2, jump}[h.rng.Intn(4)]
		g.press = []int{button, button}
	case h.firing && tick%2 == 0:
		g.press = []int{fire}
	}
}

// someoneNear is the place of one of the three nearest others that have a record, the game's own View being what a player has to go by.
func (h *stressHuman) someoneNear(g *loadGame, own [3]float64) ([3]float64, bool) {
	type near struct {
		at [3]float64
		d  float64
	}
	var found []near
	for _, e := range g.World {
		if !e.Alive || e.Last == nil {
			continue
		}
		at := e.Last.Position
		d := math.Hypot(at[0]-own[0], at[2]-own[2])
		if d > 0.5 && d < 40 && math.Abs(at[1]-own[1]) < 10 {
			found = append(found, near{at, d})
		}
	}
	if len(found) == 0 {
		return [3]float64{}, false
	}
	slices.SortFunc(found, func(a, b near) int { return int(a.d*100) - int(b.d*100) })
	return found[h.rng.Intn(min(3, len(found)))].at, true
}

// stressSwaps has a player of the crowd change hero every few seconds, as players on a losing team do, within its role.
func stressSwaps(ctx context.Context, srv *server.Server, s setup, seats []*fullSeat, stop <-chan struct{}) {
	if len(seats) == 0 {
		return
	}
	rng := rand.New(rand.NewSource(99))
	each := 90 * time.Second / time.Duration(len(seats))
	for {
		select {
		case <-stop:
			return
		case <-time.After(each):
		}
		seat := seats[rng.Intn(len(seats))]
		names := fullHeroes[seat.role]
		if hero, ok := s.deps.Heroes.Find(names[rng.Intn(len(names))]); ok {
			_, _ = srv.SwitchHero(ctx, seat.account, hero.GUID) // refused for one who is not in a match: it is one try
		}
	}
}

// stressSpareSearch has the accounts no match took wait in the queue; stressSpareCancel takes them out before the seats search.
func stressSpareSearch(t *testing.T, spare []*stressUser) {
	key := lobbytest.QueueKey(guidname.CardQuickPlay)
	stressAll(t, spare, func(u *stressUser) error {
		if _, err := u.ask(44201, func() { u.c.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": key}) }); err != nil {
			return err
		}
		u.c.Send(jamgroups.Matchmake, 44103, jamcodec.Message{"+0x78": []any{uint64(1)}})
		return nil
	})
}

func stressSpareCancel(t *testing.T, spare []*stressUser) {
	key := lobbytest.QueueKey(guidname.CardQuickPlay)
	stressAll(t, spare, func(u *stressUser) error {
		u.cancelSearch(key)
		return nil
	})
}

// stressGame plays the full matches through the queue, while the spare accounts wait in it.
func stressGame(t *testing.T, srv *server.Server, log *lineLog, h *lobbytest.Harness, seats []*fullSeat, spare []*stressUser, step func(string, func() string)) {
	if len(seats) == 0 {
		return
	}
	matches := len(seats) / fullSeats
	step(fmt.Sprintf("%d matches pop and connect", matches), func() string {
		first := searchAndPop(t, h, seats, matches)
		stressSpareSearch(t, spare)
		step(fmt.Sprintf("%d full matches played to their end", matches), func() string {
			t.Run("play", func(t *testing.T) {
				for id, group := range first {
					t.Run(id.Label(), func(t *testing.T) {
						t.Parallel()
						playFullMatch(t, srv, log, h, id, group)
					})
				}
			})
			return "played"
		})
		return "(the time holds the matches)"
	})
	stressSpareCancel(t, spare)
	for _, seat := range seats {
		if seat.left {
			continue // its match ended when its games left, and its lobby client reads what that says when it next searches
		}
		if _, err := awaitAll(seat.client, fullHomeWait, 53003, 24304); err != nil {
			t.Errorf("%s's lobby client after the match: %v", seat.name, err)
		}
	}
	if t.Failed() {
		t.Fatalf("after the matches\n%s", warnings(log, h.Log.Text()))
	}
}

// stressChurn has the seats search again; in the middle of the new matches one player of each drops without a goodbye and returns to the
// lobby. Everyone then leaves as a game does.
func stressChurn(t *testing.T, srv *server.Server, h *lobbytest.Harness, seats []*fullSeat, spare []*stressUser, step func(string, func() string)) {
	if len(seats) == 0 {
		return
	}
	matches := len(seats) / fullSeats
	var groups [][]*fullSeat
	step(fmt.Sprintf("%d new matches pop and connect", matches), func() string {
		for _, group := range searchAndPop(t, h, seats, matches) {
			groups = append(groups, group)
		}
		return "connected"
	})
	stressSpareSearch(t, spare)
	step("the matches begin and fight", func() string {
		for _, group := range groups {
			for _, seat := range group {
				seat.setFight(t, true)
			}
		}
		time.Sleep(10 * time.Second)
		for _, group := range groups {
			if _, err := srv.SetRemainingTime(t.Context(), group[0].account, 1); err != nil {
				t.Logf("the phase time: %v", err)
			}
		}
		time.Sleep(20 * time.Second)
		if path := os.Getenv("OPENWATCH_STRESS_HEAP"); path != "" {
			f, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			runtime.GC()
			if err := pprof.Lookup("heap").WriteTo(f, 0); err != nil {
				t.Error(err)
			}
		}
		return "fought"
	})
	step("one of each match drops and returns to the lobby", func() string {
		var returns, handshakes stressTimes
		var wg sync.WaitGroup
		for _, group := range groups {
			seat := group[len(group)-1]
			seat.halt()
			seat.dropGame(t)
			seat.client.Close()
			wg.Go(func() {
				began := time.Now()
				seat.client = h.Login(seat.name)
				handshakes.add(time.Since(began))
				if _, err := awaitAll(seat.client, stressAnswerWait, 20500, 20502, 20505, 20402); err != nil {
					t.Errorf("%s returns: %v", seat.name, err)
				}
				returns.add(time.Since(began))
			})
		}
		wg.Wait()
		time.Sleep(20 * time.Second)
		return "the whole login " + returns.take()
	})
	stressSpareCancel(t, spare)
	step("all leave", func() string {
		for _, group := range groups {
			for _, seat := range group[:len(group)-1] {
				seat.halt()
				if err := seat.leaveGame(); err != nil {
					t.Errorf("%s leaves: %v", seat.name, err)
				}
			}
		}
		return "left"
	})
	// Their pumps read what the lobby says from here on.
}

// stressSolo has each account start a match of its own, plays those the server took for a while and has everyone leave. give, when set, takes
// an account the server did not take out of its queue.
func stressSolo(t *testing.T, s setup, srv *server.Server, h *lobbytest.Harness, far *farGames, users []*stressUser, name string, step func(string, func() string), start, give func(u *stressUser)) {
	seats := make([]*fullSeat, len(users))
	human := os.Getenv("OPENWATCH_STRESS_PLAYERS") != "scripted"
	for i, u := range users {
		u.quiet()
		seats[i] = newFullSeat(t, s, h, u.name, u.c, i)
		seats[i].far = far
		seats[i].link = stressLinkOf(t, i)
		if human {
			seats[i].human = i + 1
			seats[i].script = newStressHuman(i).play
		}
	}
	var mu sync.Mutex
	var playing []*fullSeat
	step(name+": each starts a match of its own", func() string {
		var times stressTimes
		var wg sync.WaitGroup
		for i, seat := range seats {
			wg.Go(func() {
				began := time.Now()
				start(users[i])
				got, err := awaitAll(seat.client, stressSoloWait, 20600)
				if err != nil {
					return // the server did not take it: counted below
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
				seat.setFight(t, true)
				times.add(time.Since(began))
				mu.Lock()
				playing = append(playing, seat)
				mu.Unlock()
			})
		}
		wg.Wait()
		return fmt.Sprintf("%d of %d got one; the time to connect %s", len(playing), len(seats), times.take())
	})
	step(name+": they play", func() string {
		time.Sleep(10 * time.Second)
		for _, seat := range playing {
			if _, err := srv.SetRemainingTime(t.Context(), seat.account, 1); err != nil {
				t.Logf("the phase time: %v", err)
			}
		}
		time.Sleep(stressSoloPlay - 10*time.Second)
		return "played"
	})
	step(name+": all leave", func() string {
		for _, seat := range playing {
			seat.halt()
			if err := seat.leaveGame(); err != nil {
				t.Errorf("%s leaves: %v", seat.name, err)
			}
		}
		for _, u := range users {
			u.pump()
		}
		if give != nil {
			for _, u := range users {
				give(u)
			}
		}
		for began := time.Now(); time.Since(began) < time.Minute; time.Sleep(100 * time.Millisecond) {
			if left, err := srv.Snapshot(t.Context()); err == nil && len(left) == 0 {
				return "the matches are gone"
			}
		}
		return "matches are still there after a minute"
	})
}

// stressEmpty waits for the matches and sessions to end and judges what stayed: goroutines left behind by anything that came.
func stressEmpty(t *testing.T, srv *server.Server, h *lobbytest.Harness, bare int) {
	began := time.Now()
	for {
		left, err := srv.Snapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(left) == 0 && len(h.Server.Sessions()) == 0 {
			break
		}
		if time.Since(began) > 3*time.Minute {
			t.Errorf("%d matches and %d sessions are still there", len(left), len(h.Server.Sessions()))
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	stressPrint("all gone after %v", time.Since(began).Round(time.Millisecond))
	time.Sleep(2 * time.Second)
	runtime.GC()
	runtime.GC()
	stressPrint("the end: %s", stressState(h))
	if left := runtime.NumGoroutine(); left > bare+5 {
		t.Errorf("%d goroutines, from %d before the crowd", left, bare)
		pprof.Lookup("goroutine").WriteTo(os.Stdout, 1)
	}
}
