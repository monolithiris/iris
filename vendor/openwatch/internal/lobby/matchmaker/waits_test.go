// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/services"
	"openwatch/internal/testutil"
)

func TestRoleWaitsScaleWithQueuedRole(t *testing.T) {
	t.Parallel()
	m := &Matchmaker{
		rules: map[uint64]QueueRules{
			guidname.CardQuickPlay:           {},
			guidname.CardCompetitiveSeason32: {Competitive: true},
		},
		settings: Settings{},
	}
	tank := &Ticket{
		Card: guidname.CardQuickPlay,
		Members: []Member{{
			Account: &accounts.Account{ID: 1},
			Roles:   []int{2},
		}},
	}
	m.tickets = []*Ticket{tank}
	waits := m.RoleWaits(guidname.CardQuickPlay)
	if got := secondsOf(waits, guidname.IdentifierTank); got != 60 {
		t.Errorf("one tank: tank wait %d, want 60", got)
	}
	if got := secondsOf(waits, guidname.IdentifierDamage); got != 0 {
		t.Errorf("one tank: damage wait %d, want 0", got)
	}
	if got := secondsOf(waits, 0); got != 0 {
		t.Errorf("one tank: flex wait %d, want 0, the shortest role's (damage and support are empty)", got)
	}

	m.tickets = append(m.tickets, &Ticket{
		Card: guidname.CardQuickPlay,
		Members: []Member{{
			Account: &accounts.Account{ID: 2},
			Roles:   []int{2},
		}},
	})
	waits = m.RoleWaits(guidname.CardQuickPlay)
	if got := secondsOf(waits, guidname.IdentifierTank); got != 120 {
		t.Errorf("two tanks: tank wait %d, want 120", got)
	}

	m.tickets = []*Ticket{
		{Card: guidname.CardQuickPlay, Members: []Member{{Account: &accounts.Account{ID: 1}, Roles: []int{2}}}},
		{Card: guidname.CardQuickPlay, Members: []Member{{Account: &accounts.Account{ID: 2}, Roles: []int{2}}}},
		{Card: guidname.CardQuickPlay, Members: []Member{{Account: &accounts.Account{ID: 3}, Roles: []int{3}}}},
		{Card: guidname.CardQuickPlay, Members: []Member{{Account: &accounts.Account{ID: 4}, Roles: []int{1}}}},
		{Card: guidname.CardQuickPlay, Members: []Member{{Account: &accounts.Account{ID: 5}, Roles: []int{1}}}},
		{Card: guidname.CardQuickPlay, Members: []Member{{Account: &accounts.Account{ID: 6}, Roles: []int{1}}}},
	}
	waits = m.RoleWaits(guidname.CardQuickPlay)
	if got := secondsOf(waits, 0); got != 60 {
		t.Errorf("mixed roles: flex wait %d, want 60 (min of 120/60/180)", got)
	}

	m.tickets = nil
	for i := 0; i < 21; i++ {
		m.tickets = append(m.tickets, &Ticket{
			Card: guidname.CardCompetitiveSeason32,
			Members: []Member{{
				Account: &accounts.Account{ID: uint64(i + 1)},
				Roles:   []int{1},
			}},
		})
	}
	waits = m.RoleWaits(guidname.CardCompetitiveSeason32)
	if got := secondsOf(waits, guidname.IdentifierDamage); got != content.RoleWaitSeconds(21) {
		t.Errorf("21 competitive damage: %d, want over-cap", got)
	}
	if got := secondsOf(waits, 0); got != 0 {
		t.Errorf("21 competitive damage: flex wait %d, want 0 (empty tank/support)", got)
	}
}

func TestRoleWaitsZeroWhenEarlyStartMet(t *testing.T) {
	t.Parallel()
	m := &Matchmaker{
		rules:    map[uint64]QueueRules{guidname.CardQuickPlay: {}},
		settings: Settings{MinimumPlayers: 1},
		tickets: []*Ticket{{
			Card:    guidname.CardQuickPlay,
			Members: []Member{{Account: &accounts.Account{ID: 1}, Roles: []int{1}}},
		}},
	}
	for _, w := range m.RoleWaits(guidname.CardQuickPlay) {
		if w.Seconds != 0 {
			t.Errorf("early start: role %#x wait %d, want 0", w.Role, w.Seconds)
		}
	}
}

func secondsOf(waits []content.RoleWait, role uint64) int {
	for _, w := range waits {
		if w.Role == role {
			return w.Seconds
		}
	}
	return -1
}

// BenchmarkWaitEstimates is the work of one send of a card's waits outside the locks: Quick Play's four role cards over
// its searching parties. All damage is the dear case: no roster fills, so each trial runs to its step limit.
func BenchmarkWaitEstimates(b *testing.B) {
	rules, err := LoadRules(filepath.Join(testutil.DataDir(b), "game_queues_174.json"))
	if err != nil {
		b.Fatal(err)
	}
	for _, mix := range []struct {
		name  string
		roles [][]int
	}{{"mixed", [][]int{{1}, {2}, {3}, {1, 2}, nil}}, {"damage", [][]int{{1}}}} {
		for _, n := range []int{10, 100, 1000} {
			in := waitInput{card: guidname.CardQuickPlay, rules: rules[guidname.CardQuickPlay], hostable: true,
				slots: roleSlots(rules[guidname.CardQuickPlay], 0), samples: measured(60), now: time.Unix(1e9, 0)}
			for i := range n {
				in.waiting = append(in.waiting, &Ticket{Card: guidname.CardQuickPlay, Members: []Member{{&accounts.Account{ID: uint64(i + 1)}, mix.roles[i%len(mix.roles)]}}})
			}
			b.Run(fmt.Sprintf("%s/%d", mix.name, n), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					in.estimates()
				}
			})
		}
	}
}

// quietEnv is an Env for a matchmaker whose benchmark asks it for nothing but its log.
type quietEnv struct{ Env }

func (quietEnv) Infof(string, ...any) {}
func (quietEnv) Warnf(string, ...any) {}

// BenchmarkWaitInput is the part of a send of a card's waits that holds the locks: the copy of the card's searching
// parties and recent waits.
func BenchmarkWaitInput(b *testing.B) {
	data := testutil.DataDir(b)
	rules, err := LoadRules(filepath.Join(data, "game_queues_174.json"))
	if err != nil {
		b.Fatal(err)
	}
	maps, err := catalog.LoadGameMaps(data, nil)
	if err != nil {
		b.Fatal(err)
	}
	for _, n := range []int{10, 1000} {
		m := New(quietEnv{}, maps, rules, Settings{})
		for i := range n {
			m.tickets = append(m.tickets, &Ticket{Card: guidname.CardQuickPlay, Members: []Member{{&accounts.Account{ID: uint64(i + 1)}, []int{1}}}})
			m.recordWait(guidname.CardQuickPlay, 1+i%3, float64(time.Now().Unix()-60), i%10 == 0)
		}
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				m.waitInputOf(guidname.CardQuickPlay)
			}
		})
	}
}

// measured are recent real waits of Quick Play's matches, all of this many seconds and in no role.
func measured(seconds float64) map[waitKey][]waitSample {
	return map[waitKey][]waitSample{{guidname.CardQuickPlay, anyRoleWait, false}: {{time.Unix(1e9, 0), seconds}}}
}

// quickPlayInput is Quick Play with full teams (2 of each role a team), real waits of 60 s and these players
// searching, one per ticket, by their picks.
func quickPlayInput(t *testing.T, picks [][]int) waitInput {
	t.Helper()
	rules, err := LoadRules(filepath.Join(testutil.DataDir(t), "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	in := waitInput{card: guidname.CardQuickPlay, rules: rules[guidname.CardQuickPlay], hostable: true,
		slots: roleSlots(rules[guidname.CardQuickPlay], 0), samples: measured(60), now: time.Unix(1e9, 0)}
	for i, p := range picks {
		in.waiting = append(in.waiting, &Ticket{Card: guidname.CardQuickPlay, Members: []Member{{&accounts.Account{ID: uint64(i + 1)}, p}}})
	}
	return in
}

func roleWaits(in waitInput) (damage, tank, support int) {
	w := in.estimates()
	return secondsOf(w, guidname.IdentifierDamage), secondsOf(w, guidname.IdentifierTank), secondsOf(w, guidname.IdentifierSupport)
}

// Catches: the real waits ignoring which roles the queue lacks. Two tanks and two supports search and no damage: a
// damage player is what the next match needs, so damage reads the shortest wait and tank and support the same longer one.
func TestTheRoleTheQueueLacksReadsTheShortestWait(t *testing.T) {
	t.Parallel()
	damage, tank, support := roleWaits(quickPlayInput(t, [][]int{{2}, {2}, {3}, {3}}))
	if damage != 60 || tank != support {
		t.Fatalf("damage %d s, tank %d s, support %d s: want damage the real 60 s and tank = support", damage, tank, support)
	}
	if tank != 3*damage {
		t.Fatalf("tank %d s, want three times damage's %d s: (2+1)/4 seats against (0+1)/4", tank, damage)
	}
}

// Catches: a crowded role reading the wait of a role nobody picked. Eight damage players and one of each other role
// search: damage reads the longest wait, capped at crowdCap times the scarcest role's.
func TestACrowdedRoleReadsTheLongestWait(t *testing.T) {
	t.Parallel()
	picks := [][]int{{2}, {3}}
	for range 8 {
		picks = append(picks, []int{1})
	}
	damage, tank, support := roleWaits(quickPlayInput(t, picks))
	if damage != int(crowdCap)*tank || tank != support {
		t.Fatalf("damage %d s, tank %d s, support %d s: want damage %v times tank", damage, tank, support, crowdCap)
	}
}

// Catches: All Roles players counted on every role, so they hide the role the queue lacks. Two tanks, two supports and
// four players who picked every role: the roster search seats the four in damage, so damage is no longer scarce and
// reads what tank and support read.
func TestAllRolesPlayersCountForTheRoleTheQueueLacks(t *testing.T) {
	t.Parallel()
	all := []int{1, 2, 3}
	damage, tank, _ := roleWaits(quickPlayInput(t, [][]int{{2}, {2}, {3}, {3}, all, all, all, all}))
	if damage < tank {
		t.Fatalf("damage %d s, tank %d s: the All Roles players should fill damage first", damage, tank)
	}
}

// Catches: the searches of a moment ago forgotten as soon as their players were matched, and a card with no real waits
// reading anything but its counted players. Nobody searches, but damage was searched ten times in the last minutes:
// damage reads longer than tank. Without real waits the same card reads no wait at all.
func TestRecentSearchesOfARoleKeepItsWaitLong(t *testing.T) {
	t.Parallel()
	in := quickPlayInput(t, nil)
	in.searches = map[int]float64{1: 10, 2: 1, 3: 1}
	damage, tank, _ := roleWaits(in)
	if damage <= tank {
		t.Fatalf("damage %d s, tank %d s: want damage longer after its run of searches", damage, tank)
	}
	in.samples = nil
	for _, w := range in.estimates() {
		if w.Seconds != 0 {
			t.Fatalf("a card with nobody searching and no real waits reads %d s on role %#x", w.Seconds, w.Role)
		}
	}
}

// Catches: real waits older than waitMaxAge still read, so a card quiet for hours keeps the waits of its last busy
// evening. The 60 s waits are seven hours old: two damage searchers read the counted 120 s.
func TestOldRealWaitsAreForgotten(t *testing.T) {
	t.Parallel()
	in := quickPlayInput(t, [][]int{{1}, {1}})
	in.now = in.now.Add(7 * time.Hour)
	if damage, _, _ := roleWaits(in); damage != content.RoleWaitSeconds(2) {
		t.Fatalf("damage %d s, want the counted %d s", damage, content.RoleWaitSeconds(2))
	}
}

// Catches: a pass that does not shorten a crowded role's wait. Eight damage players and one of each other role search:
// damage with a pass reads the scarcest role's wait.
func TestAPassCutsACrowdedRolesWait(t *testing.T) {
	t.Parallel()
	picks := [][]int{{2}, {3}}
	for range 8 {
		picks = append(picks, []int{1})
	}
	w := quickPlayInput(t, picks).estimates()
	damage, tank := w[3], w[1]
	if damage.Role != guidname.IdentifierDamage || tank.Role != guidname.IdentifierTank {
		t.Fatalf("roles out of order: %+v", w)
	}
	if damage.WithPass != tank.Seconds || damage.WithPass >= damage.Seconds {
		t.Fatalf("damage with a pass %d s (without %d s), want the scarcest role's %d s", damage.WithPass, damage.Seconds, tank.Seconds)
	}
}

// Catches: a priority pass that does not move its party up. Three damage parties wait for two seats, the youngest with
// a pass: the roster takes it and the oldest.
func TestAPartyWithAPriorityPassIsSeatedFirst(t *testing.T) {
	t.Parallel()
	var tickets []*Ticket
	for i := range 3 {
		party := &services.Party{PassesTaken: map[uint64]bool{}}
		tickets = append(tickets, &Ticket{Party: party, Card: guidname.CardQuickPlay, Since: float64(i),
			Members: []Member{{&accounts.Account{ID: uint64(i + 1)}, []int{1}}}})
	}
	tickets[2].Party.PassesTaken[3] = true
	byPriority(tickets)
	roster := BuildRoster(tickets, Ruleset{TeamSizes: []int{1, 1}}, nil, 0, nil)
	if roster == nil {
		t.Fatal("no roster")
	}
	var seated []uint64
	for _, team := range roster.Teams {
		for _, s := range team {
			seated = append(seated, s.Account.ID)
		}
	}
	slices.Sort(seated)
	if !slices.Equal(seated, []uint64{1, 3}) {
		t.Fatalf("seated %v, want [1 3]: the pass holder and the oldest", seated)
	}
}

// Catches: passes paid for a match not played as All Roles.
func TestOnlyAllRolesEarnsPasses(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		picks []int
		want  bool
	}{{[]int{1, 2, 3}, true}, {[]int{3, 1, 2}, true}, {[]int{1, 2}, false}, {[]int{1}, false}, {nil, false}} {
		if got := allRoles(c.picks); got != c.want {
			t.Errorf("allRoles(%v) = %v, want %v", c.picks, got, c.want)
		}
	}
}

// Catches: the flex card reading the longest role's wait. All Roles players are seated in the role the match lacks, so
// with tanks crowding the queue the flex card reads what damage and support read, not tank's.
func TestTheFlexCardReadsTheShortestRole(t *testing.T) {
	t.Parallel()
	w := quickPlayInput(t, [][]int{{2}, {2}, {2}, {2}}).estimates()
	flex, tank, damage := w[0], w[1], w[3]
	if flex.Role != 0 || tank.Seconds <= damage.Seconds || flex.Seconds != damage.Seconds {
		t.Fatalf("flex %d s, tank %d s, damage %d s: want flex = the shortest role's", flex.Seconds, tank.Seconds, damage.Seconds)
	}
	in := quickPlayInput(t, [][]int{{2}, {2}})
	in.samples = nil // counted: tank 120 s, damage and support none
	if got := in.estimates()[0].Seconds; got != 0 {
		t.Fatalf("counted flex %d s, want the shortest role's 0", got)
	}
}

// Catches: a role a running match has a free seat for reading the wait of a new match. Nobody searches; an open match
// lacks one tank: tank and the flex card read "< 1 min", damage its real wait.
func TestAFreeSeatOfAnOpenMatchReadsSoon(t *testing.T) {
	t.Parallel()
	in := quickPlayInput(t, nil)
	in.joinSlot = in.rules.Roles
	in.rooms = []Room{{Free: []int{1, 0}, Roles: []map[int]int{{1: 2, 2: 1, 3: 2}, {1: 2, 2: 2, 3: 2}}}}
	w := in.estimates()
	if tank := secondsOf(w, guidname.IdentifierTank); tank != waitSoon {
		t.Errorf("tank %d s, want %d s: the open match lacks a tank", tank, waitSoon)
	}
	if flex := secondsOf(w, 0); flex != waitSoon {
		t.Errorf("flex %d s, want %d s", flex, waitSoon)
	}
	if damage := secondsOf(w, guidname.IdentifierDamage); damage == waitSoon {
		t.Errorf("damage reads %d s, but the open match has no damage seat", damage)
	}
}

// sendEnv is an Env for a matchmaker whose waits are sent in a test: a log that says nothing and its own state lock.
type sendEnv struct {
	Env
	state *sync.Mutex
}

func (sendEnv) Infof(string, ...any)        {}
func (sendEnv) Warnf(string, ...any)        {}
func (e sendEnv) StateLock() sync.Locker    { return e.state }
func (sendEnv) Game() gamehost.GameHost     { return nil }
func (sendEnv) Content() *content.Content   { return nil }
func (sendEnv) Player(uint64) Player        { return nil }
func (sendEnv) NotifyParty(*services.Party) {}

// Catches: the same waits sent again to every party on the card's role screens at each send. A role check with nobody
// searching, then a send with nothing changed, sends nothing; a tank's search sends the new waits once.
func TestWaitsAreSentOnlyWhenTheyChange(t *testing.T) {
	t.Parallel()
	data := testutil.DataDir(t)
	rules, err := LoadRules(filepath.Join(data, "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	maps, err := catalog.LoadGameMaps(data, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := New(sendEnv{state: &sync.Mutex{}}, maps, rules, Settings{})
	m.Schedule = func(time.Duration, func()) {} // the test sends itself
	var sent [][]content.RoleWait
	m.NotifyWaits = func(_ uint64, waits []content.RoleWait) { sent = append(sent, waits) }
	card := uint64(guidname.CardQuickPlay)
	send := func() {
		m.mu.Lock()
		m.reportWaits(card)
		m.mu.Unlock()
		m.sendWaits()
	}
	m.RoleWaits(card) // the check is given the counted waits
	m.sendWaits()
	if len(sent) != 0 {
		t.Fatalf("an empty card's first send sent %v, what the check was given", sent)
	}
	send()
	if len(sent) != 0 {
		t.Fatalf("a send with nothing changed sent %v", sent)
	}
	m.mu.Lock()
	m.tickets = append(m.tickets, &Ticket{Card: card, Members: []Member{{&accounts.Account{ID: 1}, []int{2}}}})
	m.mu.Unlock()
	send()
	if len(sent) != 1 || secondsOf(sent[0], guidname.IdentifierTank) != content.RoleWaitSeconds(1) {
		t.Fatalf("after a tank's search: sent %v, want one send with the tank's wait", sent)
	}
}

// Catches: the role count that skips a roster trial skipping one that would start a match. Over many small random
// queues of Quick Play with full teams, each time it says a role is short, the roster search finds no roster either.
func TestARoleShortQueueBuildsNoRoster(t *testing.T) {
	t.Parallel()
	choices := [][]int{{1}, {2}, {3}, {1, 2}, {2, 3}, {1, 3}, nil}
	rng := rand.New(rand.NewPCG(1, 2))
	base := quickPlayInput(t, nil)
	short := 0
	for i := 0; i < 2000 && short < 60; i++ { // a short queue's search runs to its step limit: 60 of them
		var picks [][]int
		in := base
		in.waiting = nil
		for j := range 11 + rng.IntN(4) {
			p := choices[rng.IntN(len(choices))]
			picks = append(picks, p)
			in.waiting = append(in.waiting, &Ticket{Card: in.card, Members: []Member{{&accounts.Account{ID: uint64(j + 1)}, p}}})
		}
		pick := choices[rng.IntN(len(choices))]
		ruleset := in.rules.Rulesets[0]
		human := ruleset
		human.TeamSizes = in.rules.HumanSizes(ruleset.TeamSizes, ruleset.FreeForAll)
		if !in.roleShort(human, pick) {
			continue
		}
		short++
		probe := &Ticket{Card: in.card, Members: []Member{{Account: &accounts.Account{}, Roles: pick}}}
		if r := BuildRoster(append(slices.Clip(in.waiting), probe), human, in.rules.Roles, 0, nil); r != nil {
			t.Fatalf("role short, but a roster fills: picks %v, probe %v", picks, pick)
		}
	}
	if short == 0 {
		t.Fatal("no queue was role short: the test checks nothing")
	}
}
