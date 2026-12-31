// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
	"openwatch/internal/audit"
	"openwatch/internal/catalog"
	"openwatch/internal/game/match"
	"openwatch/internal/gamehost"
	"openwatch/internal/guid"
	"openwatch/internal/version"
)

// The acts on the running server: who is on it, its matches, its settings, its log and its audit log.

func (srv *Server) registerAdminActs(a *admin.Server) {
	a.Handle("server.info", srv.serverInfo)
	a.Handle("players", srv.listPlayers)
	a.Handle("heroes", func(map[string]string) (any, error) {
		rows := []heroRow{}
		for _, h := range srv.lobby.GameHeroes.All() {
			rows = append(rows, heroRow{guid.Format(h.GUID), h.Name, h.Role})
		}
		return map[string][]heroRow{"heroes": rows}, nil
	})
	a.Handle("bodies", func(args map[string]string) (any, error) {
		return map[string][]bodyRow{"bodies": bodyRows(srv.lobby.GameHeroes, args["kind"])}, nil
	})
	a.Handle("bots", srv.listBots)
	a.Handle("queue.accuracy", func(map[string]string) (any, error) {
		rows := []queueAccuracyRow{}
		for _, r := range srv.mm.QueueAccuracy() {
			rows = append(rows, queueAccuracyRow{Card: guid.Format(r.Card), CardName: srv.mm.CardName(r.Card), Pick: r.Pick,
				Pass: r.Pass, Players: r.Players, NoEstimate: r.NoEstimate, Shown: r.Shown, Waited: r.Waited, Bias: r.Bias,
				Error: r.Error, Kept: r.Kept})
		}
		return map[string][]queueAccuracyRow{"queue_accuracy": rows}, nil
	})
	a.Handle("matches", srv.listMatches)
	a.HandleAudited("match.end", srv.endMatch, "id")
	a.HandleAudited("signins.clear", srv.clearSignIns)
	a.Handle("log.tail", srv.logTail)
	a.Handle("settings", func(map[string]string) (any, error) {
		return map[string][]settingRow{"settings": srv.settingRows()}, nil
	})
	a.HandleAuditedRedacted("setting.set", srv.setSetting, redactSwitchAudit, "name", "value")
	a.Handle("audit.list", srv.listAudit)
}

// askGame is the context of the calls to the game server that one act makes.
func (srv *Server) askGame() (context.Context, context.CancelFunc) {
	return context.WithTimeout(srv.lobby.Context(), 10*time.Second)
}

// runningMatches are the matches of the game server that have not ended. Never call it with the lobby's state lock held.
func (srv *Server) runningMatches() ([]gamehost.MatchSnapshot, error) {
	ctx, cancel := srv.askGame()
	defer cancel()
	all, err := srv.game.Snapshot(ctx)
	if err != nil {
		return nil, fmt.Errorf("the game server did not list its matches: %w", err)
	}
	return slices.DeleteFunc(all, func(m gamehost.MatchSnapshot) bool { return m.Ended }), nil
}

// matchText is a match's id as the acts write and take it.
func matchText(id gamehost.MatchID) string {
	return fmt.Sprintf("%016X-%016X", uint64(id[0]), uint64(id[1]))
}

// runningMatch is the running match with the id of an argument.
func (srv *Server) runningMatch(text string) (gamehost.MatchSnapshot, error) {
	matches, err := srv.runningMatches()
	if err != nil {
		return gamehost.MatchSnapshot{}, err
	}
	for _, m := range matches {
		if strings.EqualFold(matchText(m.Match), strings.TrimSpace(text)) {
			return m, nil
		}
	}
	return gamehost.MatchSnapshot{}, fmt.Errorf("no running match has the id %q: openwatch admin matches lists them", text)
}

type listenersReply struct {
	BattleNet      string `json:"battlenet"`
	BattleNetRPC   string `json:"battlenet_rpc"`
	Lobby          string `json:"lobby"`
	GameUDP        string `json:"game_udp"`
	PasswordSignIn string `json:"password_signin"`
}

type serverInfoReply struct {
	Version         string         `json:"version"`
	Started         string         `json:"started"`
	Uptime          int64          `json:"uptime_s"`
	Listeners       listenersReply `json:"listeners"`
	RegisteredGames int            `json:"registered_games"`
	Matches         int            `json:"matches"`
	Players         int            `json:"players"`
	Searching       int            `json:"searching"`
}

func (srv *Server) serverInfo(map[string]string) (any, error) {
	matches, err := srv.runningMatches()
	if err != nil {
		return nil, err
	}
	players := 0
	for _, session := range srv.lobby.Sessions() {
		if session.LoggedIn() {
			players++
		}
	}
	return serverInfoReply{
		Version: version.Commit, Started: srv.started.UTC().Format(time.RFC3339), Uptime: int64(time.Since(srv.started) / time.Second),
		Listeners:       listenersReply{srv.stallAddr.String(), srv.rpcAddr.String(), srv.lobbyAddr.String(), srv.gameAddr.String(), srv.signOnAddr.String()},
		RegisteredGames: len(srv.RegisteredGames()), Matches: len(matches), Players: players, Searching: srv.mm.Waiting(),
	}, nil
}

type playerRow struct {
	Account string `json:"account"`
	Name    string `json:"name"`
	State   string `json:"state"`
	Card    string `json:"card,omitempty"`
	Match   string `json:"match,omitempty"`
	Hero    string `json:"hero,omitempty"`
	accountFields
}

func (srv *Server) listPlayers(args map[string]string) (any, error) {
	want, err := fieldsArg(args["fields"], accountFieldNames)
	if err != nil {
		return nil, err
	}
	matches, err := srv.runningMatches()
	if err != nil {
		return nil, err
	}
	type seat struct{ match, hero string }
	playing := map[uint64]seat{}
	for _, m := range matches {
		for _, p := range m.Players {
			playing[p.Account] = seat{matchText(m.Match), p.Hero}
		}
	}
	queued := srv.mm.Queued()
	rows := []playerRow{}
	var profiles []*accounts.Profile // of the rows
	for _, session := range srv.lobby.Sessions() {
		account := session.Account()
		if account == nil || !session.LoggedIn() {
			continue
		}
		row := playerRow{Account: account.Name, Name: account.BattleTag(), State: "menu"}
		if at, ok := playing[account.ID]; ok {
			row.State, row.Match, row.Hero = "match", at.match, at.hero
		} else if card, ok := queued[account.ID]; ok {
			row.State, row.Card = "queue", guid.Format(card)
		}
		rows, profiles = append(rows, row), append(profiles, account.Profile)
	}
	if len(want) > 0 {
		func() {
			srv.lobby.LockState()
			defer srv.lobby.UnlockState()
			for i, p := range profiles {
				rows[i].accountFields = profileFields(p, want)
			}
		}()
	}
	slices.SortFunc(rows, func(a, b playerRow) int { return strings.Compare(a.Account, b.Account) })
	return map[string][]playerRow{"players": rows}, nil
}

type heroRow struct {
	GUID string `json:"guid"`
	Name string `json:"name"`
	Role string `json:"role"`
}

// bodyRow is a body a bot can play: a playable hero, or a body of the graph data that the hero select never offers (training
// bots, mission characters).
type bodyRow struct {
	GUID string `json:"guid"` // as the bot act takes it
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
	NPC  bool   `json:"npc"`
	Body string `json:"body,omitempty"` // the entity of an NPC
}

// bodyRows are the spawnable bodies of the table: all of them, or only the playable heroes (kind hero) or the NPCs (kind npc).
func bodyRows(heroes *catalog.GameHeroes, kind string) []bodyRow {
	rows := []bodyRow{}
	if heroes == nil {
		return rows
	}
	kind = word(kind)
	for _, h := range heroes.All() {
		if kind == "npc" && !h.NPC || kind == "hero" && h.NPC {
			continue
		}
		row := bodyRow{GUID: guid.Format(h.GUID), Name: h.Name, Role: h.Role, NPC: h.NPC}
		if h.NPC && h.Body != 0 {
			row.Body = guid.Format(h.Body)
		}
		rows = append(rows, row)
	}
	return rows
}

type botRow struct {
	Account string `json:"account"`
	Name    string `json:"name"`
	Hero    string `json:"hero"`
	Match   string `json:"match"`
	Entity  string `json:"entity"`
}

func (srv *Server) listBots(args map[string]string) (any, error) {
	matches, err := srv.runningMatches()
	if err != nil {
		return nil, err
	}
	names := srv.connectedNames()
	rows := []botRow{}
	for _, m := range matches {
		for _, b := range m.Bots {
			owner, connected := names[b.Owner]
			for _, p := range m.Players {
				if !connected && p.Account == b.Owner {
					owner = p.Name
				}
			}
			if args["account"] == "" || accounts.SameName(owner, args["account"]) {
				rows = append(rows, botRow{owner, b.Name, b.Hero, matchText(m.Match), fmt.Sprintf("%08X", b.Entity)})
			}
		}
	}
	return map[string][]botRow{"bots": rows}, nil
}

// queueAccuracyRow is how close a queue card's shown waits came to the real ones for one pick (queue.accuracy).
type queueAccuracyRow struct {
	Card       string  `json:"card"`
	CardName   string  `json:"card_name"`
	Pick       string  `json:"pick"` // damage, tank, support or flex
	Pass       bool    `json:"pass"`
	Players    int     `json:"players"`     // matched players whose card showed a wait
	NoEstimate int     `json:"no_estimate"` // matched players whose card showed none
	Shown      int     `json:"shown_s"`     // medians, seconds
	Waited     int     `json:"waited_s"`
	Bias       int     `json:"bias_s"`  // real minus shown: above 0, the card promised too short
	Error      int     `json:"error_s"` // the gap either way
	Kept       float64 `json:"kept"`    // share whose wait fell under the minute the card showed
}

type matchPlayerRow struct {
	Account string `json:"account"`
	Name    string `json:"name"`
	Hero    string `json:"hero"`
	Team    int    `json:"team"`
	State   string `json:"state"`
}

type matchRow struct {
	ID       string           `json:"id"`
	Label    string           `json:"label"`
	Card     string           `json:"card,omitempty"`
	CardName string           `json:"card_name,omitempty"`
	Map      string           `json:"map"`
	Mode     string           `json:"mode"`
	MapGUID  string           `json:"map_guid,omitempty"`
	ModeGUID string           `json:"mode_guid,omitempty"`
	Phase    string           `json:"phase"`
	Elapsed  int64            `json:"elapsed_s"`
	Players  []matchPlayerRow `json:"players"`
}

func (srv *Server) listMatches(map[string]string) (any, error) {
	matches, err := srv.runningMatches()
	if err != nil {
		return nil, err
	}
	names := srv.connectedNames()
	rows := []matchRow{}
	for _, m := range matches {
		row := matchRow{ID: matchText(m.Match), Label: m.Label, Map: m.Map, Mode: m.Mode, Phase: "waiting",
			Elapsed: max(0, int64(float64(time.Now().UnixMilli())/1000-m.Started)), Players: []matchPlayerRow{}}
		if m.Card != 0 {
			row.Card, row.CardName = guid.Format(m.Card), srv.mm.CardName(m.Card)
		}
		if m.MapGUID != 0 && m.ModeGUID != 0 {
			row.MapGUID, row.ModeGUID = guid.Format(m.MapGUID), guid.Format(m.ModeGUID)
		}
		for _, p := range m.Players {
			if p.State == "playing" || p.State == "loading" && row.Phase == "waiting" {
				row.Phase = p.State
			}
			name, connected := names[p.Account]
			if !connected {
				name = p.Name
			}
			row.Players = append(row.Players, matchPlayerRow{name, p.Name, p.Hero, p.Team, p.State})
		}
		rows = append(rows, row)
	}
	return map[string][]matchRow{"matches": rows}, nil
}

type matchEndReply struct {
	Ended    bool   `json:"ended"`
	ID       string `json:"id"`
	SentHome int    `json:"sent_home"`
	Message  string `json:"message"`
}

// endMatch sends every player of a match away; a match without players closes by itself.
func (srv *Server) endMatch(args map[string]string) (any, error) {
	m, err := srv.runningMatch(args["id"])
	if err != nil {
		return nil, err
	}
	ctx, cancel := srv.askGame()
	defer cancel()
	sent, err := sendAway(ctx, srv.game, m.Match)
	if err != nil {
		return nil, fmt.Errorf("%s is not over: %w", m.Label, err)
	}
	return matchEndReply{true, matchText(m.Match), sent,
		fmt.Sprintf("%s: %d players sent away; it closes when their games have left", m.Label, sent)}, nil
}

// sendAway takes every player out of a match. One who cannot be taken out does not keep the others in it.
func sendAway(ctx context.Context, game gamehost.GameHost, id gamehost.MatchID) (sent int, err error) {
	lineup, err := game.Lineup(ctx, id)
	if err != nil {
		return 0, fmt.Errorf("the game server did not list its players: %w", err)
	}
	failed := 0
	for _, p := range lineup {
		switch how, takeErr := game.TakeOut(ctx, p.Account, id, "the admin ended the match"); {
		case takeErr != nil:
			if failed++; err == nil {
				err = takeErr
			}
		case how != "had left already": // what the game server says of a player who went by itself
			sent++
		}
	}
	if failed > 0 {
		return sent, fmt.Errorf("%d players were sent away, %d were not: %w", sent, failed, err)
	}
	return sent, nil
}

type clearReply struct {
	Cleared int    `json:"cleared"`
	Left    int    `json:"left"`
	Message string `json:"message"`
}

func (srv *Server) clearSignIns(map[string]string) (any, error) {
	arrived := map[uint64]bool{}
	for _, session := range srv.lobby.Sessions() {
		arrived[session.SignIn()] = true
	}
	connected := srv.connectedNames()
	cleared, left := srv.store.Clear(func(cid uint64, account string) bool {
		_, online := connected[accounts.ID(account)]
		return online || arrived[cid]
	})
	return clearReply{cleared, left,
		fmt.Sprintf("%d unused sign-ins forgotten; %d stay, of players who are connected or signed in a short while ago", cleared, left)}, nil
}

// settingRow is a switch as the acts settings and changes list it.
type settingRow struct {
	Name        string   `json:"name"`
	Value       string   `json:"value"`
	Default     string   `json:"default"`
	Kind        string   `json:"kind"` // choice or text
	Choices     []string `json:"choices,omitempty"`
	Description string   `json:"description,omitempty"`
	Group       string   `json:"group,omitempty"`
	Test        bool     `json:"test,omitempty"` // a test or experiment switch (every switch is now)
	Changed     bool     `json:"changed"`
}

func (srv *Server) settingRows() []settingRow {
	rows := []settingRow{}
	for _, sw := range srv.switches.List() {
		val := sw.Value
		if strings.EqualFold(sw.Name, SignUpSwitch) && val != "" {
			val = "<set>"
		}
		row := settingRow{Name: sw.Name, Value: val, Kind: "text", Test: true}
		if help, ok := match.SwitchHelp(sw.Name); ok {
			row.Description, row.Group, row.Choices = help.Text, help.Group, help.Choices
		}
		if len(row.Choices) > 0 {
			row.Kind = "choice"
		}
		row.Changed = sw.Value != "" && sw.Value != row.Default
		rows = append(rows, row)
	}
	return rows
}

type settingReply struct {
	Name    string `json:"name"`
	Value   string `json:"value"`
	Message string `json:"message"`
}

func (srv *Server) setSetting(args map[string]string) (any, error) {
	name, value := strings.TrimSpace(args["name"]), strings.TrimSpace(args["value"])
	rows := srv.settingRows()
	i := slices.IndexFunc(rows, func(r settingRow) bool { return r.Name == name })
	if i < 0 {
		return nil, fmt.Errorf("no setting is called %q: openwatch admin settings lists them", name)
	}
	if choices := rows[i].Choices; value != "" && len(choices) > 0 && !slices.Contains(choices, value) {
		return nil, fmt.Errorf("%s takes %s, or nothing to take it off, not %q", name, strings.Join(choices, ", "), value)
	}
	if err := srv.switches.Set(name, value); err != nil {
		return nil, err
	}
	if err := srv.kept.save(); err != nil {
		return nil, notKept(err)
	}
	replyVal := value
	if strings.EqualFold(name, SignUpSwitch) {
		if value == "" {
			replyVal = "<cleared>"
		} else {
			replyVal = "<set>"
		}
	}
	message := name + " is set to " + replyVal
	if value == "" {
		message = name + " is taken off"
	}
	return settingReply{name, replyVal, message}, nil
}

type auditRow struct {
	Seq   uint64            `json:"seq"`
	Time  string            `json:"time"`
	Actor string            `json:"actor"`
	Act   string            `json:"act"`
	Args  map[string]string `json:"args"`
}

func (srv *Server) listAudit(args map[string]string) (any, error) {
	limit, err := limitArg(args["limit"])
	if err != nil {
		return nil, err
	}
	var after uint64
	if text := strings.TrimSpace(args["after"]); text != "" {
		if after, err = strconv.ParseUint(text, 10, 64); err != nil {
			return nil, fmt.Errorf("after is %q, not the number of an entry", text)
		}
	}
	entries, err := audit.Recent(srv.security.auditPath, after, limit)
	if err != nil {
		return nil, fmt.Errorf("the audit log: %w", err)
	}
	rows := make([]auditRow, 0, len(entries))
	for _, e := range entries {
		row := auditRow{e.Seq, e.TimeText(), e.Actor, e.Act, map[string]string{}}
		for k, v := range e.Fields {
			row.Args[k] = v
		}
		rows = append(rows, row)
	}
	total, head := srv.security.audit.Head()
	return struct {
		Entries []auditRow `json:"entries"`
		Total   uint64     `json:"total"`
		Head    string     `json:"head"`
	}{rows, total, head}, nil
}
