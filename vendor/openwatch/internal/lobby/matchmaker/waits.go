// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// The estimated waits on the role cards of a role queue (56200), worked out from who searches the card and how long
// the players its matches took had waited.
//
// - A card whose searching players already start a match reads no wait on any role: it pops at once.
// - A pick of the role that would start a match now reads waitSoon ("< 1 min"): the card's searching parties and one
// more player who picked that role fill a roster as planMatch builds it, with the card's players to start. So does a
// pick that a free seat of one of the card's open matches takes, as nextJoin places a party: the pop joins it there
// at once.
// - A card none of whose matches took anyone lately reads each role's searching players times content's
// secondsPerPop (content.RoleWaitSeconds); nobody searching reads no wait.
// - Once its matches took players, a card reads their real waits. A role waits as long as its seats are wanted. A
// role's demand is its searching players plus the card's searches that ended lately, matched or cancelled
// (patternHalfLife), so a run of damage searches keeps damage long after its players were matched; a player who
// searches counts once, as searching, until their search ends. A player who picked several roles counts for the one
// of them with the least demand per seat, where the roster search seats them. A role's pressure is its demand, with
// the one asking, per seat it has in a match, against the scarcest role's: the scarcest role reads 1, a role twice
// as wanted 2, at most crowdCap. A card whose matches seat any player anywhere (no role slots, or a match that
// starts with fewer players) has no pressure.
// - The wait of pressure 1 is the shortest recent wait of a role of the card (the mean of the real waits of the
// players its matches took), else the card's mean. A role waits that times its pressure, halfway to its own recent
// mean when it has one.
// - The flex card (All Roles) reads the shortest wait of the roles: its player is seated in whichever role the match
// lacks, and earns priority passes for it (passes.go).
// - A priority pass seats its party before the parties without one (byPriority), so its holder waits for the
// scarcest role only, behind the role's other passes: the pressure of those passes and the asker against the
// scarcest role, at least 1, times the recent mean wait of the passes of the role, else the wait of pressure 1. While
// the card is counted, a pass waits for the passes of its role ahead of it, at least "< 1 min", also with no wait.
// - Every wait is capped for the client's "> 20 min" band (content.CapRoleWaitSeconds).
//
// The lobby sends a party in a card's role check the card's last waits when the check starts (RoleWaits), and the new
// ones (NotifyWaits) each time a party starts or stops searching the card, spends a pass in it, or a match of it pops,
// and when a check starts on waits not worked out lately: at most once per waitsDelay, on a timer, and only when they
// changed. That send takes the locks only to copy what the waits are worked out from and to hand them over; the
// roster trials and the game server's list of the card's open matches run with no lock held, so a large queue or a
// slow game server never holds up the lobby's handlers.

const (
	waitSoon        = 30            // seconds: the card reads "< 1 min"
	crowdCap        = 4.0           // a crowded role waits at most this many times the scarcest one
	waitSamples     = 20            // the real waits kept per card, role and pass
	waitMaxAge      = 6 * time.Hour // older waits are dropped, so a quiet card goes back to counting its players
	patternHalfLife = 10 * time.Minute
	waitsDelay      = 2 * time.Second  // a burst of searches is one estimate and one send
	waitsStale      = 30 * time.Second // a card's last waits older than this are worked out again for a new role check
	anyRoleWait     = 0                // the role of a card's own samples, and of the flex card
)

// waitRoles are the role cards in the order of 56200: the flex card, then tank, support and damage.
var waitRoles = []struct {
	number int
	guid   uint64
}{{anyRoleWait, 0}, {2, guidname.IdentifierTank}, {3, guidname.IdentifierSupport}, {1, guidname.IdentifierDamage}}

// waitBoard is what the waits are worked out from. It is guarded by m.mu.
type waitBoard struct {
	samples  map[waitKey][]waitSample  // the real waits of the players of the card's matches, newest last
	searches map[uint64]*searchPattern // each card's recent searches by role
	last     map[uint64]lastWaits      // each card's waits as last worked out
	dirty    map[uint64]bool           // the cards whose waits changed since
	due      bool                      // a send is scheduled or running
	again    bool                      // something changed while it ran: another send follows it
}

type waitKey struct {
	card uint64
	role int
	pass bool // the waits of players who held a priority pass
}

type waitSample struct {
	at      time.Time
	seconds float64
}

type lastWaits struct {
	at    time.Time
	waits []content.RoleWait
}

// searchPattern is a card's ended searches by role, each weighing less by half every patternHalfLife: a player adds 1
// over the roles they picked.
type searchPattern struct {
	at    time.Time
	roles map[int]float64
}

// decayed is the pattern as of now.
func (p *searchPattern) decayed(now time.Time) map[int]float64 {
	factor := math.Exp2(-float64(now.Sub(p.at)) / float64(patternHalfLife))
	out := make(map[int]float64, len(p.roles))
	for role, n := range p.roles {
		out[role] = n * factor
	}
	return out
}

// waitInput is a copy of what a card's waits are worked out from, taken with the locks held and read without them.
type waitInput struct {
	card     uint64
	rules    QueueRules
	hostable bool
	minimum  int
	fills    bool            // FillsRunning: a match that is on takes players too, not only one waiting for them
	joinSlot map[int]int     // the role slots a join keeps, as nextJoin; nil when any player takes any seat
	rooms    []Room          // the card's open matches that take a party now, as the game server listed them
	canPlay  map[int]int     // the searching players who picked each role (canPlayOf), counted once per estimate
	waiting  []*Ticket       // the card's searching parties; a ticket's members do not change once it is made
	avoid    Apart           // the avoids of the searching players, read with the state lock held
	passes   map[int]int     // the searching players who hold a priority pass, by the role it is for
	slots    map[int]float64 // the seats of each role in a match; nil when any player takes any seat
	searches map[int]float64 // the searches that ended lately, by role (searchPattern)
	samples  map[waitKey][]waitSample
	now      time.Time
}

// RoleWaits are the estimated waits for a role queue card's role cards (56200): the card's last waits, or its
// searching players counted when it has none yet. Waits not worked out lately are worked out again and sent with
// NotifyWaits when they differ.
func (m *Matchmaker) RoleWaits(card uint64) []content.RoleWait {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.NotifyWaits == nil {
		return m.waitInputOf(card).counted()
	}
	last, ok := m.waits.last[card]
	if !ok || last.at.IsZero() {
		if m.waits.last == nil {
			m.waits.last = map[uint64]lastWaits{}
		}
		// Counted now, and kept with no time as what the check was given: the send works them out.
		last = lastWaits{waits: m.waitInputOf(card).counted()}
		m.waits.last[card] = last
	}
	if m.now().Sub(last.at) > waitsStale {
		m.reportWaits(card)
	}
	return slices.Clone(last.waits)
}

// now is m.Now, or the clock for a matchmaker made without New.
func (m *Matchmaker) now() time.Time {
	if m.Now == nil {
		return time.Now()
	}
	return m.Now()
}

// reportWaits schedules a send of the card's new waits. The caller holds m.mu.
func (m *Matchmaker) reportWaits(card uint64) {
	if m.NotifyWaits == nil {
		return
	}
	if m.waits.dirty == nil {
		m.waits.dirty = map[uint64]bool{}
	}
	m.waits.dirty[card] = true
	if m.waits.due {
		m.waits.again = true
		return
	}
	m.waits.due = true
	m.Schedule(waitsDelay, m.sendWaits)
}

// reportWaitsOf reports each card among the tickets. The caller holds m.mu.
func (m *Matchmaker) reportWaitsOf(tickets []*Ticket) {
	for _, t := range tickets {
		if t != nil {
			m.reportWaits(t.Card)
		}
	}
}

// sendWaits works out the waits of the cards that changed, with no lock held, and hands those that differ from the
// card's last ones to NotifyWaits.
func (m *Matchmaker) sendWaits() {
	var inputs []waitInput
	var game gamehost.GameHost
	sent := false
	defer func() {
		if sent {
			return
		}
		// A panic in the estimate ends this send only: its cards are sent again by the next one.
		m.locked(func() {
			for _, in := range inputs {
				m.waits.dirty[in.card] = true
			}
			m.waits.again = false
			m.waits.due = true
			m.Schedule(waitsStale, m.sendWaits)
		})
	}()
	m.locked(func() {
		m.waits.again = false
		for card := range m.waits.dirty {
			inputs = append(inputs, m.waitInputOf(card))
		}
		clear(m.waits.dirty)
		game = m.env.Game()
	})
	results := make(map[uint64][]content.RoleWait, len(inputs))
	for _, in := range inputs {
		in.rooms = m.openRooms(game, in)
		results[in.card] = in.estimates()
		m.env.Infof("[MM] Card 0x%X waits: %s (%s)", in.card, waitsText(results[in.card]), in.startText())
	}
	m.locked(func() {
		if m.waits.last == nil {
			m.waits.last = map[uint64]lastWaits{}
		}
		now := m.now()
		for card, waits := range results {
			if !slices.Equal(m.waits.last[card].waits, waits) && m.NotifyWaits != nil {
				m.NotifyWaits(card, waits)
			}
			m.waits.last[card] = lastWaits{now, waits} // after the send: a send that fails is tried again
		}
		sent = true
		m.waits.due = false
		if m.waits.again {
			m.waits.again = false
			m.waits.due = true
			m.Schedule(waitsDelay, m.sendWaits)
		}
	})
}

// waitInputOf copies what the card's waits are worked out from. The caller holds m.mu, and the lobby's state lock when
// the copy is read outside it.
func (m *Matchmaker) waitInputOf(card uint64) waitInput {
	rules := m.RulesOf(card)
	pool := queuePool(card)
	hostable, known := m.hostable[pool] // CanHost's answer, when it gave one
	if !known {
		hostable = len(m.mapChoices(rules.Maps, rules.Rulesets)) > 0
	}
	in := waitInput{card: card, rules: rules, hostable: hostable, minimum: m.PlayersToStart(card),
		passes: map[int]int{}, samples: map[waitKey][]waitSample{}, now: m.now()}
	if in.minimum == 0 && len(rules.AI) > 0 {
		in.minimum = 1 // as planMatch: a card that gives a team to the AI starts with whoever waits
	}
	in.slots = roleSlots(rules, in.minimum)
	in.fills = m.FillsRunning(card)
	in.joinSlot = rules.Roles
	for _, t := range m.tickets { // flying tickets are already leaving for a match
		if queuePool(t.Card) != pool {
			continue
		}
		in.waiting = append(in.waiting, t)
		for _, member := range t.Members {
			if t.Party == nil || !t.Party.PassesTaken[member.Account.ID] {
				continue
			}
			if role, ok := t.Party.PassRoles[member.Account.ID]; ok {
				in.passes[int(role)]++
			}
		}
	}
	byPriority(in.waiting) // as planMatch tries them
	in.avoid = apartOf(in.waiting, in.now)
	if p := m.waits.searches[card]; p != nil {
		in.searches = p.decayed(in.now)
	}
	for key, s := range m.waits.samples {
		if key.card == card && len(s) > 0 {
			in.samples[key] = slices.Clone(s)
		}
	}
	return in
}

// openRooms are the card's open matches that take a party now (nextJoin's test), for a role queue's card while
// parties may be placed in one; asked with no lock held.
func (m *Matchmaker) openRooms(game gamehost.GameHost, in waitInput) []Room {
	if game == nil || len(in.rules.Roles) == 0 || in.startsAtOnce() {
		return nil
	}
	infos, err := game.OpenMatches(m.callContext(), queuePool(in.card))
	if err != nil {
		return nil // the estimate goes without them, as the pop does
	}
	var rooms []Room
	for _, info := range infos {
		if info.Waiting || in.fills {
			rooms = append(rooms, Room{Free: info.Free, Roles: info.Roles})
		}
	}
	return rooms
}

// seatOpen says whether a free seat of one of the card's open matches takes one player who picked these roles (none:
// any), as nextJoin places a party.
func (in waitInput) seatOpen(pick []int) bool {
	probe := []Member{{Account: &accounts.Account{}, Roles: pick}}
	for _, room := range in.rooms {
		if _, _, ok := place(probe, room, in.joinSlot, in.avoid, yetiPreferredTeam(in.card)); ok {
			return true
		}
	}
	return false
}

// roleSlots are the seats of each role in a match of the card, when its role slots seat the players; nil when no role
// mix is set: the card has no role slots, or a match starts with fewer players, where the slots only cap each role.
func roleSlots(rules QueueRules, minimum int) map[int]float64 {
	if len(rules.Roles) == 0 || len(rules.Rulesets) == 0 {
		return nil
	}
	first := rules.Rulesets[0]
	full, teams := 0, 0
	for _, n := range rules.HumanSizes(first.TeamSizes, first.FreeForAll) {
		full += n
		if n > 0 {
			teams++
		}
	}
	if minimum != 0 && minimum < full {
		return nil
	}
	out := make(map[int]float64, len(rules.Roles))
	for role, n := range rules.Roles {
		out[role] = float64(n * teams)
	}
	return out
}

// noteSearch adds a ticket's search, which ends, to its card's recent searches. The caller holds m.mu.
func (m *Matchmaker) noteSearch(t *Ticket) {
	card := t.Card
	if m.waits.searches == nil {
		m.waits.searches = map[uint64]*searchPattern{}
	}
	now := m.now()
	p := m.waits.searches[card]
	if p == nil {
		p = &searchPattern{roles: map[int]float64{}}
		m.waits.searches[card] = p
	}
	p.roles, p.at = p.decayed(now), now
	for _, member := range t.Members {
		picks := member.picks()
		for _, role := range picks {
			p.roles[role] += 1 / float64(len(picks))
		}
	}
}

// recordWait keeps the wait of a player a match of the card took, in the role they play (0: none), and whether they
// held a priority pass. The caller holds m.mu.
func (m *Matchmaker) recordWait(card uint64, role int, since float64, pass bool) {
	now := m.now()
	seconds := max(0, float64(now.UnixNano())/1e9-since)
	if m.waits.samples == nil {
		m.waits.samples = map[waitKey][]waitSample{}
	}
	keys := []waitKey{{card, role, pass}}
	if !pass && role != anyRoleWait {
		keys = append(keys, waitKey{card, anyRoleWait, false})
	}
	for _, key := range keys {
		kept := append(m.waits.samples[key], waitSample{now, seconds})
		m.waits.samples[key] = kept[max(0, len(kept)-waitSamples):]
	}
}

// meanWait is the mean recent wait on the card of the role, with or without a pass; false without one.
func (in waitInput) meanWait(role int, pass bool) (float64, bool) {
	cutoff := in.now.Add(-waitMaxAge)
	sum, n := 0.0, 0
	for _, s := range in.samples[waitKey{in.card, role, pass}] {
		if !s.at.Before(cutoff) {
			sum += s.seconds
			n++
		}
	}
	if n == 0 {
		return 0, false
	}
	return sum / float64(n), true
}

// searching is the number of players in the card's searching parties.
func (in waitInput) searching() int {
	n := 0
	for _, t := range in.waiting {
		n += len(t.Members)
	}
	return n
}

// startsAtOnce says whether the card's searching players already start a match.
func (in waitInput) startsAtOnce() bool { return in.minimum > 0 && in.searching() >= in.minimum }

// counted are the waits of a card none of whose matches took anyone lately, in the order of waitRoles: each role's
// searching players times content's secondsPerPop, the flex card the shortest of them; none when the searching players
// already start a match.
func (in waitInput) counted() []content.RoleWait {
	out := make([]content.RoleWait, len(waitRoles))
	for i, r := range waitRoles {
		out[i].Role = r.guid
	}
	if in.startsAtOnce() {
		return out
	}
	count := map[int]int{}
	for _, t := range in.waiting {
		for _, member := range t.Members {
			for _, r := range member.picks() {
				count[r]++
			}
		}
	}
	for i, r := range waitRoles[1:] {
		w := &out[i+1]
		w.Seconds = content.RoleWaitSeconds(count[r.number])
		if !content.TakesPasses(r.guid) {
			continue
		}
		// The client draws the pass line of a role that takes passes whatever 56200 says, "> 0 MINS" for no wait.
		w.WithPass = waitSoon
		if w.Seconds > 0 {
			w.WithPass = min(w.Seconds, max(waitSoon, content.RoleWaitSeconds(in.passes[r.number])))
		}
	}
	out[0].Seconds = shortestOf(out[1:])
	return out
}

// shortestOf is the shortest wait of the roles.
func shortestOf(roles []content.RoleWait) int {
	shortest := roles[0].Seconds
	for _, w := range roles[1:] {
		shortest = min(shortest, w.Seconds)
	}
	return shortest
}

// demand is each role's searching players and recent searches. A player who picked several roles counts for the one of
// them with the least demand per seat; they are counted after the players who picked one.
func (in waitInput) demand() map[int]float64 {
	d := make(map[int]float64, len(in.slots))
	for role, n := range in.searches {
		d[role] = n
	}
	perSeat := func(role int) float64 { return d[role] / in.slots[role] }
	var several [][]int
	for _, t := range in.waiting {
		for _, member := range t.Members {
			if picks := member.picks(); len(picks) == 1 {
				d[picks[0]]++
			} else {
				several = append(several, picks)
			}
		}
	}
	for _, picks := range several {
		best := -1
		for _, role := range picks {
			if in.slots[role] > 0 && (best < 0 || perSeat(role) < perSeat(best)) {
				best = role
			}
		}
		if best >= 0 {
			d[best]++
		}
	}
	return d
}

// pressures are each role's demand, with the one asking, per seat, against the scarcest role's (at most crowdCap), and
// that least demand per seat; nil without role slots.
func (in waitInput) pressures() (map[int]float64, float64) {
	if len(in.slots) == 0 {
		return nil, 0
	}
	d := in.demand()
	least := math.Inf(1)
	for role, seats := range in.slots {
		least = min(least, (d[role]+1)/seats)
	}
	out := make(map[int]float64, len(in.slots))
	for role, seats := range in.slots {
		out[role] = min(crowdCap, (d[role]+1)/seats/least)
	}
	return out, least
}

// shortestWait is the wait of pressure 1: the shortest recent mean of a role of the card, else the card's mean; false
// when the card's matches took nobody lately.
func (in waitInput) shortestWait() (float64, bool) {
	shortest, known := 0.0, false
	for _, r := range waitRoles[1:] {
		if mean, ok := in.meanWait(r.number, false); ok && (!known || mean < shortest) {
			shortest, known = mean, true
		}
	}
	if known {
		return shortest, true
	}
	return in.meanWait(anyRoleWait, false)
}

// clampWait is a wait a card shows: at least waitSoon, capped for the client's band.
func clampWait(seconds float64) int {
	return content.CapRoleWaitSeconds(int(max(seconds, waitSoon)))
}

// estimates are the card's waits in the order of waitRoles.
func (in waitInput) estimates() []content.RoleWait {
	out := in.counted()
	if in.startsAtOnce() {
		return out
	}
	base, measured := in.shortestWait()
	pressure, least := in.pressures()
	in.canPlay = in.canPlayOf()
	// A player who picked a role fits only seats a player who picked none fits too: when the flex probe starts no
	// match, no role's probe does, and its trials are skipped.
	anyStarts := in.startsNow(nil)
	for i, r := range waitRoles {
		var pick []int
		if r.number != anyRoleWait {
			pick = []int{r.number}
		}
		if anyStarts && (pick == nil || in.startsNow(pick)) || in.seatOpen(pick) {
			out[i].Seconds = waitSoon
			if content.TakesPasses(r.guid) {
				out[i].WithPass = waitSoon
			}
			continue
		}
		if !measured {
			continue // the counted wait
		}
		wait := base
		if r.number != anyRoleWait {
			if p, ok := pressure[r.number]; ok {
				wait *= p
			}
			if mean, ok := in.meanWait(r.number, false); ok {
				wait = (wait + mean) / 2
			}
		}
		out[i].Seconds = clampWait(wait)
		if !content.TakesPasses(r.guid) {
			continue
		}
		passWait := base
		if mean, ok := in.meanWait(r.number, true); ok {
			passWait = mean
		}
		if seats := in.slots[r.number]; seats > 0 {
			passWait *= min(crowdCap, max(1, float64(in.passes[r.number]+1)/seats/least))
		}
		out[i].WithPass = min(out[i].Seconds, clampWait(passWait))
	}
	out[0].Seconds = shortestOf(out[1:]) // with a role that starts a match now, "< 1 min"
	return out
}

// startsNow says whether one more player who picked these roles (none: any) would start a match of the card with its
// searching parties, in one of its rulesets, as planMatch builds the roster. A roster reads a ruleset's team sizes and
// whether it is a free for all, nothing else, so rulesets alike in those are tried once; and one that needs more players
// than are searching is not tried at all. A trial that runs is bound by the roster search's own step limit (searchLimit).
func (in waitInput) startsNow(pick []int) bool {
	if !in.hostable {
		return false
	}
	players := in.searching() + 1
	var probe *Ticket
	var tried []Ruleset
	for _, ruleset := range in.rules.Rulesets {
		human := ruleset
		human.TeamSizes = in.rules.HumanSizes(ruleset.TeamSizes, ruleset.FreeForAll)
		full := 0
		for _, n := range human.TeamSizes {
			full += n
		}
		needed := full // as BuildRoster: full teams, or the players to start when fewer
		if in.minimum != 0 && in.minimum < full {
			needed = in.minimum
		}
		if players < needed {
			continue
		}
		if slices.ContainsFunc(tried, func(r Ruleset) bool {
			return r.FreeForAll == human.FreeForAll && slices.Equal(r.TeamSizes, human.TeamSizes)
		}) {
			continue
		}
		tried = append(tried, human)
		if needed == full && in.roleShort(human, pick) {
			continue
		}
		if probe == nil {
			probe = &Ticket{Card: in.card, Members: []Member{{Account: &accounts.Account{}, Roles: pick}}}
		}
		if BuildRoster(append(slices.Clip(in.waiting), probe), human, in.rules.Roles, in.minimum, in.avoid) != nil {
			return true
		}
	}
	return false
}

// roleShort says whether too few of the searching players and one more who picked these roles can play some role to
// fill its slots in a full match of the ruleset: then no roster exists, and its trial, which would run to the roster
// search's step limit, is skipped. It holds only where a team's role slots are its every seat (as 2 of each in 6), where
// slots that cap a role also call for it.
func (in waitInput) roleShort(human Ruleset, pick []int) bool {
	if human.FreeForAll || len(in.rules.Roles) == 0 {
		return false
	}
	perTeam, teams := 0, 0
	for _, n := range in.rules.Roles {
		perTeam += n
	}
	for _, size := range human.TeamSizes {
		if size > 0 && size != perTeam {
			return false
		}
		if size > 0 {
			teams++
		}
	}
	can := in.canPlay
	if can == nil {
		can = in.canPlayOf()
	}
	probe := Member{Roles: pick}.picks()
	for role, n := range in.rules.Roles {
		have := can[role]
		if slices.Contains(probe, role) {
			have++
		}
		if have < n*teams {
			return true
		}
	}
	return false
}

// canPlayOf counts the searching players who picked each role.
func (in waitInput) canPlayOf() map[int]int {
	can := make(map[int]int, len(in.rules.Roles))
	for _, t := range in.waiting {
		for _, member := range t.Members {
			for _, r := range member.picks() {
				can[r]++
			}
		}
	}
	return can
}

// startText is the card's searching players and how many start its match, for the log.
func (in waitInput) startText() string {
	if in.minimum != 0 {
		return fmt.Sprintf("%d searching, %d start a match", in.searching(), in.minimum)
	}
	return fmt.Sprintf("%d searching, full teams start a match", in.searching())
}

func waitsText(waits []content.RoleWait) string {
	var parts []string
	for i, w := range waits {
		if i < len(waitRoles) {
			parts = append(parts, fmt.Sprintf("%s %d s", roleName(waitRoles[i].number), w.Seconds))
		}
	}
	return strings.Join(parts, ", ")
}

func roleName(number int) string {
	switch number {
	case 1:
		return "damage"
	case 2:
		return "tank"
	case 3:
		return "support"
	}
	return "flex"
}
