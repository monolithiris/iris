// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/lineup"
	"openwatch/internal/services"
)

// StartFor starts, for a connected account, what its own menu or the .map command would (the admin surface's start
// act, which tools/autotest.py drives a game with): practice is the Practice Range, tutorial the Tutorial, any other
// text a map for PlayMap with req's mode and players, the account's group with it. It returns what it started.
func (m *Matchmaker) StartFor(account uint64, what string, req MapRequest) (string, error) {
	p := m.env.Player(account)
	if p == nil {
		return "", errors.New("the account is not connected to the lobby")
	}
	switch what {
	case "practice":
		return "Practice Range", m.Practice(p)
	case "tutorial":
		return "Tutorial", m.Tutorial(p)
	}
	req.Map = what
	return m.PlayMap(p, req)
}

// Practice starts the Practice Range: the player's group goes in together, up to six on one team as in retail;
// alone, the player has it to themselves. Members already in a match stay where they are, and so does a player whose queue's
// match was found (goesToMatch).
func (m *Matchmaker) Practice(p Player) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.goesToMatch(p) {
		return nil
	}
	party := m.env.Social().PartyOf(p.Account())
	game := m.env.Game()
	accountsIn := []*accounts.Account{p.Account()}
	for _, other := range m.players(party) {
		if other.Account().ID == p.Account().ID {
			continue
		}
		if game != nil {
			if info, err := game.PlayerOf(m.callContext(), other.Account().ID); err == nil && info != nil {
				continue
			}
		}
		accountsIn = append(accountsIn, other.Account())
	}
	members := make([]Member, len(accountsIn))
	seats := make([]Seat, len(accountsIn))
	ticket := &Ticket{Party: party, Since: float64(m.Now().UnixNano()) / 1e9}
	for i, a := range accountsIn {
		members[i] = Member{Account: a}
		seats[i] = Seat{ticket, a, 0}
	}
	ticket.Members = members
	practice := catalog.PracticeRange
	practice.TeamSizes = [2]int{len(accountsIn), 0}
	return m.startTraining(practice, &Roster{Teams: [][]Seat{seats}})
}

// goesToMatch reports whether the player's client shows "Game Found!": its game goes to that match within FoundSeconds. A training
// match begun meanwhile would take the player out of it (leaveOtherGames), and the match would start one player short. The caller
// holds m.mu.
func (m *Matchmaker) goesToMatch(p Player) bool {
	if m.found[p.Account().ID] == nil {
		return false
	}
	p.Logf(`[MM] No training match during "Game Found!": the queue's match keeps its player`)
	return true
}

// Tutorial starts the tutorial for the player alone, as the training menu offers it only outside a group ("Unavailable
// while in a group", graph 0B7F). He sits on the second team: the map's spawn (tag 0x341) and the guide the mode makes (0xB55
// n57) are both its (main's matchmaker).
func (m *Matchmaker) Tutorial(p Player) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.goesToMatch(p) {
		return nil
	}
	game, ok := m.maps.Find(guidname.MapTutorial, guidname.ModeTutorial, "Tutorial", false, []int{0, 1})
	if !ok {
		return m.warnErr(errors.New("the data has no tutorial map to host"))
	}
	a := p.Account()
	ticket := &Ticket{Party: m.env.Social().PartyOf(a), Since: float64(m.Now().UnixNano()) / 1e9}
	ticket.Members = []Member{{Account: a}}
	return m.startTraining(game, &Roster{Teams: [][]Seat{nil, {{ticket, a, 0}}}})
}

func (m *Matchmaker) startTraining(game catalog.GameMap, roster *Roster) error {
	match, err := m.start(game, roster, 0)
	if err == nil && match == (gamehost.MatchID{}) {
		return m.warnErr(errors.New("the game server returned no training match"))
	}
	return err
}

// start creates the match of a roster on the game server, sends its players' games there and returns the match (zero
// when no game was handed off). Each failure is also warned, so callers that only fire may drop the result. The caller
// holds m.mu, and the lobby's state lock with it for the call: only a queue's match is made off the locks (pop).
func (m *Matchmaker) start(game catalog.GameMap, roster *Roster, card uint64) (gamehost.MatchID, error) {
	entries, handoffs, err := m.create(game, roster, card)
	if err != nil {
		return gamehost.MatchID{}, err
	}
	m.sendToGame(entries, handoffs, game.Name, game.MapGUID)
	if len(handoffs) == 0 {
		return gamehost.MatchID{}, nil
	}
	return handoffs[0].Match, nil
}

// create is start's match alone: no game is sent to it yet. The caller is start's.
func (m *Matchmaker) create(game catalog.GameMap, roster *Roster, card uint64) ([]entry, []gamehost.Handoff, error) {
	host := m.env.Game()
	if host == nil {
		return nil, nil, m.warnErr(errors.New("the game server is off (--game-port 0)"))
	}
	entries, specs, spec, err := m.prepare(game, roster, card)
	if err != nil {
		return nil, nil, m.warnErr(err)
	}
	handoffs, err := host.CreateMatch(m.callContext(), spec, specs, card)
	if err != nil {
		if !roster.Custom { // a custom game's owner reads the error where the start failed
			m.tellRefused(entries, err, false, roster.Priority)
		}
		return nil, nil, m.warnErr(fmt.Errorf("the match could not be created: %w", err))
	}
	return entries, handoffs, nil
}

// tellRefused says to the players of a match that does not start why, once to each ticket. Players who asked for it themselves (not
// queued) hear only of a full server, as any other failure of theirs is a warning in the log. With priority an admin among them reads that it did not help.
func (m *Matchmaker) tellRefused(entries []entry, err error, queued, priority bool) {
	if refusalText(err, queued, false) == "" {
		return
	}
	for _, e := range entries {
		if !e.ticket.told {
			e.player.Send(jamgroups.ChatIn, 20400, services.ServerLine(refusalText(err, queued, priority && m.isAdmin(e.player.Account()))))
		}
	}
	for _, e := range entries {
		e.ticket.told = true
	}
}

// isAdmin reports whether the account is an admin, whose .map gets the room of others on a full server.
func (m *Matchmaker) isAdmin(a *accounts.Account) bool {
	social := m.env.Social()
	return social.IsStaff != nil && social.IsStaff(a)
}

// refusalText is what tellRefused says of err, "" for nothing: each kind of full server says what ran out and when there is room again,
// and to an admin that no match could go for it.
func refusalText(err error, queued, admin bool) string {
	if !errors.Is(err, gamehost.ErrAtCapacity) {
		if queued {
			return "This server could not start your match. You stay in the queue, and it tries again."
		}
		return ""
	}
	noPriority := ""
	if admin {
		noPriority = " There is no room even with admin priority: no other match can be cancelled for yours."
	}
	if errors.Is(err, gamehost.ErrBusy) {
		why := "This server is full for now: its matches are running behind, so it cannot host another right now." + noPriority
		if queued {
			return why + " You stay in the queue, and it tries again in a few seconds."
		}
		return why + " Please try again in a few seconds."
	}
	why := "This server is full and cannot host another match right now."
	switch {
	case errors.Is(err, gamehost.ErrMatchLimit):
		why = "This server is full: it runs as many matches as its host allows."
	case errors.Is(err, gamehost.ErrNoMemory):
		why = "This server is full: it has no memory left for another match."
	case errors.Is(err, gamehost.ErrNoCores):
		why = "This server is full: its processor has no room left for another match."
	}
	why += noPriority
	if queued {
		return why + " You stay in the queue until a match has ended."
	}
	return why + " Please try again when a match has ended."
}

// warnErr warns err and returns it.
func (m *Matchmaker) warnErr(err error) error {
	m.env.Warnf("[MM] %v", err)
	return err
}

// prepare is what the game server is given for a roster's match: an entry and a player spec for each connected player
// of the roster (a custom game's spectators on gamehost.SpectatorTeam), and the map spec.
func (m *Matchmaker) prepare(game catalog.GameMap, roster *Roster, card uint64) ([]entry, []gamehost.PlayerSpec, gamehost.MapSpec, error) {
	var entries []entry
	for team, seats := range roster.Teams {
		for _, s := range seats {
			if p := m.env.Player(s.Account.ID); p != nil {
				entries = append(entries, entry{p, s.Ticket, team, s.Role})
			}
		}
	}
	for _, s := range roster.Spectators {
		if p := m.env.Player(s.Account.ID); p != nil {
			entries = append(entries, entry{p, s.Ticket, gamehost.SpectatorTeam, 0})
		}
	}
	if len(entries) == 0 {
		return nil, nil, gamehost.MapSpec{}, errors.New("none of the players is connected")
	}
	specs, err := m.gamePlayers(entries, card)
	if err != nil {
		return nil, nil, gamehost.MapSpec{}, err
	}
	spec := gamehost.MapSpec{
		MapGUID: game.MapGUID, ModeGUID: game.ModeGUID, ModeName: game.ModeName, FreeForAll: game.FreeForAll,
		TeamSizes: game.TeamSizes, Loose: game.Loose, RulesCard: game.RulesCard,
		Practice:       game.MapGUID == catalog.PracticeRange.MapGUID && game.ModeGUID == guidname.ModePracticeRange,
		PremadeRuleset: game.PremadeRuleset,
		Custom:         roster.Custom, Owner: roster.Owner, PauseOnDisconnect: roster.PauseOnDisconnect, HeroSettings: roster.HeroSettings,
		ModeRules: roster.ModeRules, CustomAI: roster.AI, MinimumLatencyNS: roster.MinimumLatencyNS,
		WorkshopNative: roster.WorkshopNative,
	}
	if card != 0 && !game.FreeForAll {
		for _, a := range m.RulesOf(card).AI {
			spec.AI = append(spec.AI, gamehost.AITeam{Team: a.Team, Level: a.Level})
		}
		spec.Fill = m.modes[queuePool(card)].FillBots || len(spec.AI) > 0 // a card that gives a team to the AI gives the players' seats left empty bots too
		if len(spec.AI) > 0 || spec.Fill {
			spec.Roles = RoleMix(m.rules, card, game.TeamSizes[0])
		}
	}
	spec.Priority = roster.Priority
	return entries, specs, spec, nil
}

// gamePlayers are what the game server takes for each entry. Each player's card goes to every game of the match
// (20308): the name, icon, level and portrait frame in the team list; on a competitive card also the rank, in a
// role queue the role.
func (m *Matchmaker) gamePlayers(entries []entry, card uint64) ([]gamehost.PlayerSpec, error) {
	specs := make([]gamehost.PlayerSpec, len(entries))
	for i, e := range entries {
		account, profile := e.player.Account(), e.player.Profile()
		record := m.env.Content().Player.Record(profile, e.player.Ident())
		raw, err := json.Marshal(record)
		if err != nil {
			return nil, err
		}
		side, _ := gamehost.ParseSide(profile.Side) // a text that is no side is no wish
		spec := gamehost.PlayerSpec{
			Account: account.ID, Name: account.Name, Hero: m.env.Content().MenuHero.Picked(profile), Team: e.team,
			Tournament: e.player.Tournament(), Role: e.role, Admin: m.isAdmin(account), Card: raw, OwnTag: m.env.Social().OwnTag(account), Skins: m.env.PlayerSkins(account),
			Cosmetics: m.env.PlayerCosmetics(account), Side: side, Settings: content.SavedValues(profile),
			Intros: m.env.Content().Collection.Intros(profile), Untrained: !profile.HeroSwitchTrainingDone, Cameras: slices.Clone(profile.SpectatorCameras),
		}
		if card != 0 {
			roleGUID, _ := content.RoleGUID(e.role)
			if rating, place, tier, ok := m.env.Content().Ranked.Rank(profile, card, roleGUID); ok {
				spec.Rank = &gamehost.Rank{Rating: rating, Place: place, Tier: tier}
			}
		}
		// The career before the match, for the summary's averages, in the category the result is filed in: the match is
		// ranked when its players have a rank (match.Ranked), so the same rank decides it here.
		spec.Career = m.env.Content().Career.Before(profile, card, spec.Rank != nil, len(m.rules[card].AI) > 0)
		specs[i] = spec
	}
	return specs, nil
}

// sendToGame sends the players' games to the match at once: what a player asked for, with no queue before it (a queue's match goes
// through land).
func (m *Matchmaker) sendToGame(entries []entry, handoffs []gamehost.Handoff, mapName string, mapGUID uint64) {
	var found []Found
	for i, e := range entries {
		if i < len(handoffs) {
			found = append(found, Found{e.player, e.ticket, handoffs[i], mapName, mapGUID, e.team})
		}
	}
	if m.leaveOtherGames(found) {
		// A game still in its old match gets the 20600 once it is on the menu (see leaveOtherGames).
		var batch []*Found
		for i := range found {
			m.found[found[i].Player.Account().ID] = &found[i]
			batch = append(batch, &found[i])
		}
		m.Schedule(AwaySeconds, func() { m.foundOver(batch) })
		return
	}
	m.enterGame(found, mapName)
}

// SeatLeft is told that the account's seat in the match is gone (conn: gamehost.Left's), and reports whether its game was still to be sent
// there: it stays in the menu then, as the Left that ends the match's chats has gone by.
func (m *Matchmaker) SeatLeft(account uint64, match gamehost.MatchID, conn uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if f := m.found[account]; f == nil || f.Handoff.Match != match || conn != 0 && f.Handoff.Conn != conn {
		return false
	}
	delete(m.found, account)
	return true
}

// leaveOtherGames sends games still in another match (the Practice Range played while searching) to the menu
// first (20304). A game that gets its 20600 in a match dials the new one through the old world's link and
// socket; when the old link's close then comes in, the client deletes that world with the new link in it, and the
// screen stays black. From the menu it makes a new world for the new match. It reports whether any game was sent.
func (m *Matchmaker) leaveOtherGames(players []Found) bool {
	game := m.env.Game()
	away := false
	for _, f := range players {
		old, err := game.Elsewhere(m.callContext(), f.Player.Account().ID, f.Handoff.Match)
		if err != nil || old == nil {
			continue
		}
		done, _ := game.TakeOut(m.callContext(), f.Player.Account().ID, old.Match, "its queue match was found")
		f.Player.Logf("[MM] %s before the queue match: %s", old.Match.Label(), done)
		away = true
	}
	return away
}

type msg struct {
	crc, id uint32
	value   content.Message
}

// deliver sends messages to a player; when its lobby connection fails, the seat in the match is freed instead.
func (m *Matchmaker) deliver(p Player, handoff gamehost.Handoff, messages ...msg) bool {
	for _, x := range messages {
		if !p.Send(x.crc, x.id, x.value) {
			p.Warnf("[!] No game, the lobby connection failed")
			m.freeSeat(handoff)
			return false
		}
	}
	return true
}

// gameFound shows each player's client "Game Found!" (53000, then 53003 with reason GameFound, see the package
// notes); the 20600 follows after wait. On a competitive card 53001 makes the match ranked and 53002 gives the
// teams, for the VERSUS loading screen.
func (m *Matchmaker) gameFound(players []Found, mapName string, wait time.Duration, roster []gamehost.LineupEntry) {
	var batch []*Found
	versus := m.versus(players, roster)
	for _, f := range players {
		f := f
		instance := lineup.Unranked
		if versus != nil {
			instance = lineup.Ranked
		}
		messages := []msg{
			{jamgroups.MatchLobby, 53000, MatchLobby(f.Ticket.Key, f.Handoff.Match)},
			{jamgroups.MatchLobby, 53001, lineup.Settings(f.Handoff.Match, f.MapGUID, instance)},
			{jamgroups.MatchLobby, 53003, LobbyLeft(f.Handoff.Match, GameFound)},
		}
		if versus != nil {
			messages = append(messages, msg{jamgroups.MatchLobby, 53002, versus})
		}
		if !m.deliver(f.Player, f.Handoff, messages...) {
			continue
		}
		// 53003 resets the client's match lobby regardless of +0x78, so clear tracked lobby state to avoid triggering
		// a duplicate leave banner when the previous match ends.
		m.env.ForgetMatchLobby(f.Player.Account().ID)
		m.found[f.Player.Account().ID] = &f
		batch = append(batch, &f)
		f.Player.Logf(`[MM] "Game Found!": %s, the game in %gs`, mapName, wait.Seconds())
	}
	if len(batch) > 0 {
		m.Schedule(wait, func() { m.foundOver(batch) })
	}
}

// ranked says whether the player's match is on a competitive card. Competitive as for the game's 20300: the lobby gives the players a rank
// there.
func (m *Matchmaker) ranked(f Found) bool {
	_, _, _, ok := m.env.Content().Ranked.Rank(f.Player.Profile(), f.Ticket.Card, 0)
	return ok
}

// versus is the match's roster (53002) from its lineup, which only a match on a competitive card asks for; else nil.
func (m *Matchmaker) versus(players []Found, lineupList []gamehost.LineupEntry) content.Message {
	if lineupList == nil {
		return nil
	}
	first := players[0]
	roster, err := lineup.Roster(lineupList, m.env.Content().Ranked, first.Ticket.Card, func(account uint64) (lineup.Online, bool) {
		p := m.env.Player(account)
		if p == nil {
			return lineup.Online{}, false
		}
		return lineup.Online{Profile: p.Profile(), Group: m.env.Social().PartyOf(p.Account()).PartyID}, true
	})
	if err != nil {
		return nil
	}
	return roster
}

// foundOver sends the players still there to the game after "Game Found!", or once their games left another match. One whose lobby
// connection closed in between gets no 20600, and its seat in the match is freed.
func (m *Matchmaker) foundOver(batch []*Found) {
	lock := m.env.StateLock()
	lock.Lock()
	defer lock.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	var going []Found
	for _, f := range batch {
		account := f.Player.Account().ID
		if m.found[account] != f {
			continue // Cancel freed its seat, or it is gone (SeatLeft)
		}
		delete(m.found, account)
		if m.online(f) {
			going = append(going, *f)
		} else {
			m.freeSeat(f.Handoff)
		}
	}
	if len(going) > 0 {
		m.enterGame(going, batch[0].MapName)
	}
}

// online says whether the player's lobby connection is still the one that got "Game Found!".
func (m *Matchmaker) online(f *Found) bool {
	current := m.env.Player(f.Player.Account().ID)
	return current == f.Player && f.Player.Online()
}

// freeSeat frees the place the game server keeps for a 20600 that will not be used. The server waits 60 s for
// each; with the wait over, its next tick drops the player as one who did not connect, and the lobby places the
// parties that wait. It asks on a goroutine of its own and waits for no answer, as the seat's match may be behind and the caller holds
// the lobby's locks; what the call fails to free goes at the end of that wait.
func (m *Matchmaker) freeSeat(h gamehost.Handoff) {
	if game := m.env.Game(); game != nil {
		m.Schedule(0, func() {
			if err := game.ReleaseHandoff(m.callContext(), h.Conn); err != nil {
				m.env.Warnf("[match] Could not free the seat of connection %d: %v", h.Conn, err)
			}
		})
	}
}

// enterGame takes the players out of General (a match has the team, match and group chats only), into the
// match's chat channel and each into its team's (services.TeamChannel), then sends 20600.
func (m *Matchmaker) enterGame(players []Found, mapName string) {
	info, err := m.hostInfo()
	if err != nil {
		m.env.Warnf("[MM] No game server address: %v", err)
		return
	}
	accountList := make([]*accounts.Account, len(players))
	for i, f := range players {
		accountList[i] = f.Player.Account()
	}
	match := players[0].Handoff.Match
	id := [2]uint64{uint64(match[0]), uint64(match[1])}
	channel := m.env.Social().OpenMatchChat(id, accountList)
	teams := m.teamChats(id, players)
	for _, f := range players {
		host := f.Player.Addrs()
		social := m.env.Social()
		ok := (!social.GeneralEnabled(f.Player.Account().ID) ||
			f.Player.Send(jamgroups.ChatIn, 20404, content.Message{"+0x78": social.General})) &&
			f.Player.Send(jamgroups.ChatIn, 20402, content.Message{"+0x78": channel}) &&
			(teams[f.Team] == nil || f.Player.Send(jamgroups.ChatIn, 20402, content.Message{"+0x78": teams[f.Team]})) &&
			f.Player.Send(jamgroups.Handoff, 20600, HandoffMessage(f.Handoff, host, info.Port))
		if !ok {
			f.Player.Warnf("[!] No 20600, the lobby connection failed")
			m.freeSeat(f.Handoff)
			continue
		}
		f.Player.Logf("[MM] Match found: %s, game server %s:%d, connection %d", mapName, host, info.Port, f.Handoff.Conn)
	}
}

// teamChats puts the players in the chats of their teams of the match and returns each team's channel; none for a
// spectator. Every server opens them, with voice chat or without: the client's team tab is a chat of its own either way,
// and with voice the client names its team voice channel after it.
func (m *Matchmaker) teamChats(match [2]uint64, players []Found) map[int]content.Message {
	members := map[int][]*accounts.Account{}
	for _, f := range players {
		if f.Team >= 0 {
			members[f.Team] = append(members[f.Team], f.Player.Account())
		}
	}
	channels := map[int]content.Message{}
	for team, list := range members {
		channels[team] = m.env.Social().OpenTeamChat(match, team, list)
	}
	return channels
}

func (m *Matchmaker) hostInfo() (gamehost.HostInfo, error) {
	if m.host != nil {
		return *m.host, nil
	}
	info, err := m.env.Game().Info(m.callContext())
	if err != nil {
		return gamehost.HostInfo{}, err
	}
	m.host = &info
	return info, nil
}

// endSearch takes the party out of the queue; the passes it spent stay spent (a match was found).
func (m *Matchmaker) endSearch(t *Ticket) {
	party := t.Party
	party.Queue = nil
	party.QueueState = 0
	clear(party.Accepted)
	clear(party.Ready)
	clear(party.PassRoles)
	clear(party.PassesTaken)
	m.env.NotifyParty(party)
}

// TicketsOf lists the waiting parties' cards with their number of players, for an operator.
