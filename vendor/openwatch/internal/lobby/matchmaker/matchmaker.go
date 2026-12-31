// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"cmp"
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/guid"
	"openwatch/internal/services"
	"openwatch/internal/tasks"
)

const (
	// FoundSeconds is how long "Game Found!" shows before the 20600 of a queue match; the client shows it for 5 s.
	FoundSeconds = 4 * time.Second
	// AwaySeconds is the least time between the 20304 that sends a game home from another match and its 20600:
	// its old world must be gone first. It closes its link in ~30 ms and deletes the world a frame after.
	AwaySeconds = time.Second
)

// Player is a connected lobby player.
type Player interface {
	Account() *accounts.Account
	Profile() *accounts.Profile
	Ident() content.Identity
	// Tournament is true when the player's game runs in tournament mode.
	Tournament() bool
	// Online is true while this is the player's current lobby connection and they are logged in.
	Online() bool
	// Send queues a message for the client and reports false when it could not: the lobby connection failed or is closed.
	Send(crc, msgID uint32, value content.Message) bool
	// Addrs is the game UDP host for handoff (dialed join host, else lobby LocalAddr).
	Addrs() string
	Logf(format string, args ...any)
	Warnf(format string, args ...any)
}

// Env is what the matchmaker needs of the lobby.
type Env interface {
	// Player is the connected player of an account, or nil.
	Player(account uint64) Player
	// Account is the saved account of an id, connected or not, or nil; it makes none.
	Account(account uint64) *accounts.Account
	// Rejoinable are the players whose game dropped out of the match and who may rejoin it (Rejoin Match), with their team.
	Rejoinable(match gamehost.MatchID) map[uint64]int
	// Game is the game server, or nil when there is none.
	Game() gamehost.GameHost
	Social() *services.Social
	Content() *content.Content
	// PlayerSkins are the skins the account has equipped, sent with the player to the game server.
	PlayerSkins(account *accounts.Account) map[uint64]gamehost.Skin
	// PlayerCosmetics is every hero's equipped sprays, emotes and voice lines.
	PlayerCosmetics(account *accounts.Account) map[uint64]gamehost.Cosmetics
	// PlayerHeroSettings is every hero's control settings the player changed.
	PlayerHeroSettings(account *accounts.Account) map[uint64]map[uint32]uint64
	NotifyParty(party *services.Party)
	// StateLock is the lobby's state lock, taken by steps that run on a timer.
	StateLock() sync.Locker
	// ForgetMatchLobby drops the match lobby the lobby remembers for an account's client.
	ForgetMatchLobby(account uint64)
	// QueueFound is told of an account whose queue's match was found, before its game goes there: it leaves the custom
	// game room it joined as a guest while it searched. It runs with the state lock held but not the matchmaker's.
	QueueFound(account uint64)
	// EndSearch takes the account's party out of its queue, and its clients with it. It runs with the state lock held but not
	// the matchmaker's.
	EndSearch(account uint64)
	Infof(format string, args ...any)
	Warnf(format string, args ...any)
}

// Settings configure a Matchmaker.
type Settings struct {
	// MinimumPlayers is the number of searching players that start a match of a card without a number of its own;
	// 0 means full teams.
	MinimumPlayers int
	// ModesPath is the file the cards' own settings are kept in; empty keeps them in memory.
	ModesPath string
	// ForcedMap is the map every queue played when the server last ran, 0 for none (SetMap).
	ForcedMap uint64
	// Persist writes the operator's file after SetMap or SetMinimumPlayers changed what it holds; it asks the Matchmaker for both, so it
	// is never called with m.mu held. Nil keeps nothing.
	Persist func() error
	// FoundSeconds is how long "Game Found!" shows; 0 sends queue matches to the game at once.
	FoundSeconds time.Duration
	// Context ends the matchmaker's calls to the game server when the server shuts down (nil: the background).
	Context context.Context
	// MapSwaps are the event variants of maps that the server's events swap in: the game plays them where it plays their base maps.
	MapSwaps []catalog.MapSwap
}

// Found is a player of a queue match while the client shows "Game Found!", until the 20600.
type Found struct {
	Player  Player
	Ticket  *Ticket
	Handoff gamehost.Handoff
	MapName string
	MapGUID uint64 // the map (53001 +0x288: the client's instance service +0x18, 408BEEE0); 0: unknown
	// Team is the player's team in the match as its roster seats it (gamehost.SpectatorTeam for a spectator).
	Team int
}

// Matchmaker puts searching parties into matches. Its methods are called with the lobby's state lock held
// (message handlers hold it; an operator's change takes it), and it takes its own lock inside. A queue's matches are made by a pop on
// a goroutine of its own, so the methods that place parties (Search, Retry) return before it has placed them.
type Matchmaker struct {
	env      Env
	maps     *catalog.GameMaps
	rules    map[uint64]QueueRules
	settings Settings
	played   map[uint64][]uint64 // the modes the game plays each map in (playedModes)
	fitting  sync.Map            // by card, the maps it can be given ([]MapRules), kept by playable

	// Schedule runs f after d on its own goroutine; tests replace it. The default one logs a panic in f, with its stack,
	// and ends only f.
	Schedule func(d time.Duration, f func())
	// Pick chooses a random index below n.
	Pick func(n int) int
	// Now is the clock.
	Now func() time.Time

	mu           sync.Mutex
	modes        map[uint64]ModeSettings
	forcedMap    uint64 // the map every queue plays, 0 for none
	hostable     map[uint64]bool
	tickets      []*Ticket
	flying       []*Ticket       // tickets out of the queue while a pop's call to the game server is about them; cancel drops one
	popping      map[uint64]bool // the cards a pop runs for; true: something changed since it looked, so it looks again (pop)
	retrying     map[uint64]bool // the cards whose queue asks again soon: the machine had no room (tryAgainLater)
	found        map[uint64]*Found
	host         *gamehost.HostInfo
	waitingRooms map[uint64]waitingRoom
	waitingSeats map[uint64]gamehost.MatchID

	// NotifyWaits, when set, is given a card's new role waits after its searching set changed, at most once per
	// waitsDelay (waits.go). It is called with the lobby's state lock and m.mu held.
	NotifyWaits func(card uint64, waits []content.RoleWait)
	waits       waitBoard                        // what the role waits are worked out from (waits.go)
	earning     map[uint64]earning               // by account, the queue match whose result pays them passes (passes.go)
	accuracy    map[accuracyKey][]accuracySample // the waits shown against the real ones (accuracy.go)
	rated       map[uint64]ratedEntry            // by account
	skillLogged map[uint64]time.Time             // by card
}

// New returns a Matchmaker over the lobby env, the hostable maps and the queue rules.
func New(env Env, maps *catalog.GameMaps, rules map[uint64]QueueRules, s Settings) *Matchmaker {
	m := &Matchmaker{
		env: env, maps: maps, rules: rules, settings: s, played: playedModes(rules, s.MapSwaps),
		Pick: rand.IntN, Now: time.Now,
		modes: LoadModes(s.ModesPath, env.Warnf), hostable: map[uint64]bool{}, found: map[uint64]*Found{}, popping: map[uint64]bool{},
	}
	if g := s.ForcedMap; g != 0 {
		switch {
		case maps == nil || !maps.Known(g):
			env.Warnf("[MM] The forced map %s kept from the last run is not in the map list: no map is forced", guid.Format(g))
		case !m.isPlayed(g):
			env.Warnf("[MM] The forced map %s kept from the last run is not used, and no map is forced: %s", m.namedMap(g), m.whyNot(QueueRules{}, g, 0))
		default:
			m.forcedMap = g
		}
	}
	m.Schedule = func(d time.Duration, f func()) {
		time.AfterFunc(d, func() { tasks.Contain(env, "a matchmaker timer", f) })
	}
	return m
}

// PlayersToStart is the minimum for the card. Yeti Hunter needs both sides. Snowball Deathmatch defaults to two.
func (m *Matchmaker) PlayersToStart(card uint64) int {
	card = queuePool(card)
	own := m.modes[card].PlayersToStart
	if card == yetiPreferHunter {
		if own == 0 {
			own = m.settings.MinimumPlayers
		}
		return max(2, own)
	}
	if own != 0 {
		return own
	}
	const snowballDeathmatch = 0x0630000000000107
	if card == snowballDeathmatch {
		return 2
	}
	return m.settings.MinimumPlayers
}

// FillsRunning says whether players who search join the card's matches that are on: unranked cards, when the
// operator says so. A match still waiting for its players takes them on every card.
func (m *Matchmaker) FillsRunning(card uint64) bool {
	card = queuePool(card)
	return m.modes[card].FillRunning && !m.RulesOf(card).Competitive
}

// Mode is a card's own settings.
func (m *Matchmaker) Mode(card uint64) ModeSettings {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.modes[queuePool(card)]
}

// SetMode saves an operator's settings for a card. Waiting players are placed again at once.
func (m *Matchmaker) SetMode(card uint64, playersToStart int, fillRunning bool) error {
	m.mu.Lock()
	card = queuePool(card)
	own := m.modes[card]
	own.PlayersToStart, own.FillRunning = playersToStart, fillRunning
	if own.inUse() {
		m.modes[card] = own
	} else {
		delete(m.modes, card)
	}
	var err error
	if m.settings.ModesPath != "" {
		err = saveModes(m.settings.ModesPath, m.modes)
	}
	m.mu.Unlock()
	m.Retry(0)
	return err
}

// force sets the forced map (0: none) and keeps it for the next start.
func (m *Matchmaker) force(mapGUID uint64) error {
	m.mu.Lock()
	m.forcedMap = mapGUID
	m.mu.Unlock()
	return m.persist()
}

// persist has the operator's file written. The caller does not hold m.mu: the writer takes it to read what it writes.
func (m *Matchmaker) persist() error {
	if m.settings.Persist == nil {
		return nil
	}
	if err := m.settings.Persist(); err != nil {
		return fmt.Errorf("set, but not kept for the next start: %w", err)
	}
	return nil
}

const (
	// NoForcedMap is what the admin surface shows, and takes, for no forced map.
	NoForcedMap = "none"
	// NoForcedMapText tells a player so; the chat commands put a full stop or more text after it.
	NoForcedMapText = "No map is forced now, so every queue card chooses among its own maps"
)

// SetMap makes every queue play the map that the text names by GUID, name or part of a name, and returns its name. NoForcedMap, a few
// older words for it and an empty text give the choice back to each card, and the name is then empty. Waiting players are placed again
// at once. The change is in force also when the error says that it could not be kept.
func (m *Matchmaker) SetMap(query string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(query)) {
	case "", NoForcedMap, "default", "off", "random":
		err := m.force(0)
		m.Retry(0)
		return "", err
	}
	id, name, err := m.maps.Match(query, m.isPlayed)
	if err != nil {
		return "", err
	}
	if !m.isPlayed(id) {
		return "", fmt.Errorf("%s cannot be the forced map: %s", named(name, id), m.whyNot(QueueRules{}, id, 0))
	}
	err = m.force(id)
	m.Retry(0)
	return name, err
}

// ForcedMapName is the name of the map every queue plays, empty when none is forced.
func (m *Matchmaker) ForcedMapName() string {
	id := m.ForcedMap()
	if id == 0 {
		return ""
	}
	if name, ok := m.maps.Name(id); ok {
		return name
	}
	return fmt.Sprintf("0x%X", id)
}

// ForcedMap is the operator's map for every queue, or 0.
func (m *Matchmaker) ForcedMap() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.forcedMap
}

// Retry places the waiting parties again: of one card, or of all (0). A setting changed, or a player left a
// match and freed a place.
func (m *Matchmaker) Retry(card uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	card = queuePool(card)
	waiting := map[uint64]bool{}
	for _, t := range m.tickets {
		pool := queuePool(t.Card)
		if card == 0 || card == pool {
			waiting[pool] = true
		}
	}
	cards := make([]uint64, 0, len(waiting))
	for c := range waiting {
		cards = append(cards, c)
	}
	slices.Sort(cards)
	for _, c := range cards {
		m.tryMatch(c)
	}
}

// TicketsOf is the number of waiting players of each card.
func (m *Matchmaker) TicketsOf() map[uint64]int {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[uint64]int{}
	for t := range m.searching {
		out[t.Card] += len(t.Members)
	}
	return out
}

// Start starts a match of the roster at once. It returns why no match was made.
func (m *Matchmaker) Start(game catalog.GameMap, roster *Roster, card uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, err := m.start(game, roster, card)
	return err
}

// Searching is the number of parties in the queues.
func (m *Matchmaker) Searching() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.tickets) + len(m.flying)
}

// InGameFound is the number of players whose client shows "Game Found!" or whose game leaves another match first.
func (m *Matchmaker) InGameFound() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.found)
}

// MinimumPlayers is the number of searching players that start a match of a card without a number of its own;
// 0 means full teams.
func (m *Matchmaker) MinimumPlayers() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.settings.MinimumPlayers
}

// SetMinimumPlayers sets the number of searching players that start a match of a card without a number of its own (0: full teams) and
// keeps it for the next start. Waiting players are placed again at once. The change is in force also when the error says that it could
// not be kept.
func (m *Matchmaker) SetMinimumPlayers(n int) error {
	m.mu.Lock()
	m.settings.MinimumPlayers = n
	m.mu.Unlock()
	err := m.persist()
	m.Retry(0)
	return err
}

// Rules is the card's rules from the data, false when it does not know the card.
func (m *Matchmaker) Rules(card uint64) (QueueRules, bool) {
	r, ok := m.rules[card]
	return r, ok
}

// Endorsements says whether the card's matches offer the endorsements after them: false only for a card whose data turns them
// off. A card the data does not know (0: a custom game or the Practice Range) offers them.
func (m *Matchmaker) Endorsements(card uint64) bool {
	r, ok := m.rules[card]
	return !ok || r.Endorsements
}

// CardMode is a card and its own settings.
type CardMode struct {
	Card uint64
	ModeSettings
}

// Modes are the cards with settings of their own, sorted by card.
func (m *Matchmaker) Modes() []CardMode {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]CardMode, 0, len(m.modes))
	for card, mode := range m.modes {
		out = append(out, CardMode{card, mode})
	}
	slices.SortFunc(out, func(a, b CardMode) int { return cmp.Compare(a.Card, b.Card) })
	return out
}

// callContext is the context of a call to the game server: the server's, so that shutdown cancels it.
func (m *Matchmaker) callContext() context.Context {
	if m.settings.Context == nil {
		return context.Background()
	}
	return m.settings.Context
}
