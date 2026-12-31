// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"

	"openwatch/internal/content"
	"openwatch/internal/fileutil"
	"openwatch/internal/game/server"
	"openwatch/internal/guid"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/logx"
	"openwatch/internal/switches"
)

// keptFile is local/operator.json (paths.Operator): what the operator chose, which a restart keeps. It is the forced map, the
// server-wide number of players to start, the settings, the Arcade's slots, the competitive season and the login limit. A queue card's own choices are kept apart, in
// matchmaking.json, by the matchmaker. A field that is left out is at its default, and the act changes shows the others.
type keptFile struct {
	ForcedMap      string            `json:"forced_map,omitempty"` // a GUID as guid.Format writes it
	PlayersToStart int               `json:"players_to_start,omitempty"`
	Settings       map[string]string `json:"settings,omitempty"`
	Arcade         map[string]string `json:"arcade,omitempty"`             // slot number to the first card of its group, or none for an empty slot
	Season         int               `json:"competitive_season,omitempty"` // left out: content.DefaultSeason
	// LoginLimit is the operator's most accounts signed in at once (login.set; 0: no limit); left out, the command
	// line's (Config.MaxSignedIn).
	LoginLimit *int `json:"login_limit,omitempty"`
}

// changesReply is the reply of changes: everything the operator set that is not at its default.
type changesReply struct {
	ForcedMap      *forcedMapRow     `json:"forced_map"`       // null when no map is forced
	PlayersToStart int               `json:"players_to_start"` // 0: the default
	Settings       []settingRow      `json:"settings"`
	Cards          []changedCard     `json:"cards"`
	Arcade         []arcadeChoiceRow `json:"arcade"`             // the slots the operator filled or emptied
	Season         int               `json:"competitive_season"` // 0: the default
	LoginLimit     *int              `json:"login_limit"`        // the operator's login limit, null when it is the command line's
}

// forcedMapRow is the map every queue plays. CannotPlay are the cards none of whose modes fit it: they keep their own maps.
type forcedMapRow struct {
	Map        string               `json:"map"`
	Name       string               `json:"name"`
	CannotPlay []matchmaker.CardRef `json:"cannot_play"`
}

// changedCard is a queue card with settings of its own.
type changedCard struct {
	Card           string `json:"card"`
	Name           string `json:"name"`
	PlayersToStart int    `json:"players_to_start"`
	FillRunning    bool   `json:"fill_running"`
	PairsChanged   bool   `json:"pairs_changed"` // a pair of a map and a mode was switched
}

// changes collects what differs from the defaults.
func (srv *Server) changes() changesReply {
	reply := changesReply{PlayersToStart: srv.mm.MinimumPlayers(), Settings: []settingRow{}, Cards: []changedCard{}, Arcade: srv.arcadeChoices(),
		LoginLimit: srv.kept.operatorLoginLimit()}
	reply.Season = chosenSeason(srv.lobby.Content.Ranked)
	if forced := srv.mm.ForcedMap(); forced != 0 {
		row := forcedMapRow{Map: guid.Format(forced), Name: srv.mm.ForcedMapName()}
		row.CannotPlay = srv.mm.CannotPlay(forced)
		reply.ForcedMap = &row
	}
	unchanged := func(row settingRow) bool { return !row.Changed }
	reply.Settings = append(reply.Settings, slices.DeleteFunc(srv.settingRows(), unchanged)...)
	for _, c := range srv.mm.Cards() {
		if c.PlayersToStart != 0 || c.FillRunning || c.Changed {
			reply.Cards = append(reply.Cards, changedCard{Card: c.Card, Name: c.Name, PlayersToStart: c.PlayersToStart,
				FillRunning: c.FillRunning, PairsChanged: c.Changed})
		}
	}
	return reply
}

// keeper writes the operator's choices to the file as they change.
type keeper struct {
	path string
	sw   *switches.Set
	// The start sets these three once it has made the parts they belong to. Without mm nothing is written.
	mm     *matchmaker.Matchmaker
	arcade *content.Arcade
	ranked *content.Ranked
	// loginLimit is the login limit the operator set, in this run or a run before; nil: none (under mu).
	loginLimit *int

	mu sync.Mutex // one write at a time; it guards loginLimit too
}

// readKept reads the operator's choices of earlier runs, none when there is no file or it cannot be read.
func readKept(path string, log logx.Logger) keptFile {
	var k keptFile
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return k
	}
	if err == nil {
		err = json.Unmarshal(raw, &k)
	}
	if err != nil {
		log.Warnf("The operator's choices in %s cannot be read, so the defaults are used until a choice changes: %v", path, err)
		return keptFile{}
	}
	return k
}

// forcedMap is the kept map every queue plays, 0 for none.
func (k keptFile) forcedMap(log logx.Logger) uint64 {
	if k.ForcedMap == "" {
		return 0
	}
	g, err := guid.Parse(k.ForcedMap)
	if err != nil {
		log.Warnf("The map %q kept from the last run is not forced: it is no GUID", k.ForcedMap)
		return 0
	}
	return g
}

// loginLimit is the login limit to start with: the operator's kept one, else the command line's.
func (k keptFile) loginLimit(commandLine int) int {
	if k.LoginLimit != nil {
		return *k.LoginLimit
	}
	return commandLine
}

// applySettings sets the kept settings.
func (k keptFile) applySettings(sw *switches.Set, log logx.Logger) {
	for name, value := range k.Settings {
		if !kept(name) {
			log.Warnf("The setting %s=%q kept from the last run is not applied: it lasts only for the run that sets it", name, value)
			continue
		}
		if err := sw.Set(name, value); err != nil { // the setting is gone, or takes other values now
			log.Warnf("The setting %s kept from the last run is not applied: %v", name, err)
		}
	}
}

// applyArcade puts the kept choices into the Arcade's slots.
func (k keptFile) applyArcade(arcade *content.Arcade, log logx.Logger) {
	for _, err := range arcade.RestoreChoices(k.Arcade) {
		log.Warnf("An Arcade choice kept from the last run is not applied: %v", err)
	}
}

// kept reports whether a setting stays across a restart. The bad network (server.EnvNetSim) does not: a server that starts
// behind a ping and loss nobody set in this run spoils every test played on it.
func kept(name string) bool { return name != server.EnvNetSim }

// chosenSeason is the number of the season an operator chose, 0 for the season the server has by itself.
func chosenSeason(ranked *content.Ranked) int {
	if ranked == nil || ranked.Current().Number == content.DefaultSeason {
		return 0
	}
	return ranked.Current().Number
}

// save writes the choices as they are now.
func (k *keeper) save() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.mm == nil {
		return errors.New("the matchmaker is not running")
	}
	file := keptFile{PlayersToStart: k.mm.MinimumPlayers(), LoginLimit: k.loginLimit, Season: chosenSeason(k.ranked)}
	if forced := k.mm.ForcedMap(); forced != 0 {
		file.ForcedMap = guid.Format(forced)
	}
	if arcade := k.arcade; arcade != nil {
		file.Arcade = arcade.KeptChoices()
	}
	for _, sw := range k.sw.List() {
		if sw.Value != "" && kept(sw.Name) {
			if file.Settings == nil {
				file.Settings = map[string]string{}
			}
			file.Settings[sw.Name] = sw.Value
		}
	}
	raw, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	if err := fileutil.WriteAtomic(k.path, append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("writing %s: %w", k.path, err)
	}
	return nil
}

// setLoginLimit keeps the operator's login limit and writes the file.
func (k *keeper) setLoginLimit(limit int) error {
	k.mu.Lock()
	k.loginLimit = &limit
	k.mu.Unlock()
	return k.save()
}

// operatorLoginLimit is the login limit the operator set, nil when none.
func (k *keeper) operatorLoginLimit() *int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.loginLimit
}
