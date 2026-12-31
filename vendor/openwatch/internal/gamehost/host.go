// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package gamehost

import (
	"context"
	"errors"
	"fmt"
)

// Errors every implementation returns for the same situations, so the lobby can tell them apart.
var (
	// ErrMatchEnded: the match has ended or never existed (JoinMatch).
	ErrMatchEnded = errors.New("gamehost: the match has ended")
	// ErrMatchFull: the match has handed out every seat it has for players, whatever its teams' sizes say (JoinMatch).
	ErrMatchFull = errors.New("gamehost: the match takes no more players")
	// ErrAlreadySeated: an account still has a seat in this competitive match (JoinMatch).
	ErrAlreadySeated = errors.New("gamehost: the account already has a match seat")
	// ErrAtCapacity: the machine cannot hold another match now (CreateMatch). Nothing of the match was made and no running match noticed;
	// when a match ends there is room again.
	ErrAtCapacity = errors.New("gamehost: the server is full")
	// ErrMatchLimit, ErrNoCores and ErrNoMemory are the ErrAtCapacity of a server that runs as many matches as its host allows, that has
	// no cores left for one more, or no memory: each has room again when a match has ended.
	ErrMatchLimit = fmt.Errorf("%w: it runs as many matches as its host allows", ErrAtCapacity)
	ErrNoCores    = fmt.Errorf("%w: its cores are taken", ErrAtCapacity)
	ErrNoMemory   = fmt.Errorf("%w: its memory is taken", ErrAtCapacity)
	// ErrBusy is an ErrAtCapacity whose room comes back in seconds, not when a match ends: the running matches skip ticks while the
	// machine's threads are all taken.
	ErrBusy = fmt.Errorf("%w for now, its matches are behind", ErrAtCapacity)
	// ErrUnavailable: the game server cannot be reached. The lobby treats this like having no game server.
	ErrUnavailable = errors.New("gamehost: the game server is not available")
)

// Errors of the test commands SpawnBot, RemoveBots, SetRemainingTime and FillUltimate.
var (
	// ErrNotPlaying: the account's game is in no match.
	ErrNotPlaying = errors.New("gamehost: the account plays in no match")
	// ErrNoTests: the account's match takes no test commands.
	ErrNoTests = errors.New("gamehost: the match takes no test commands")
	// ErrRanked: the match is competitive, and the command would change its result.
	ErrRanked = errors.New("gamehost: the match is competitive")
	// ErrNoPlayer: no player of the account's match has the name.
	ErrNoPlayer = errors.New("gamehost: no such player in the match")
	// ErrShare: a share of the ultimate's cost that is not between 0 and 1.
	ErrShare = errors.New("gamehost: the share of the ultimate is not between 0 and 1")
	// ErrNoUltimate: the account's hero has no ultimate the server runs (no hero yet, or a body whose statescript the
	// server does not run).
	ErrNoUltimate = errors.New("gamehost: the hero has no ultimate the server runs")
	// ErrDead: the account's hero is dead; the body it respawns in starts with no charge, so there is nothing to fill.
	ErrDead = errors.New("gamehost: the hero is dead")
	// ErrNoAbility: the account's hero has no ability on the logical button a cooldown test command names.
	ErrNoAbility = errors.New("gamehost: the hero has no ability on that button")
	// ErrFacing: a facing test command's angles are not numbers, or its point is where the eyes are.
	ErrFacing = errors.New("gamehost: the facing is not a direction")
	// ErrSeconds: a remaining time that is not above 0 and at most MaxPhaseSeconds.
	ErrSeconds = errors.New("gamehost: the remaining time is out of range")
	// ErrNoPhaseTimer: the match's mode graph has no phase timer now, or no mode graph runs (it failed, the mode has none, or
	// the match is the Practice Range).
	ErrNoPhaseTimer = errors.New("gamehost: the match has no phase timer now")
	// ErrNotAssembling: PhaseOptions.Assemble asked for the assemble phase's timer, and the mode's graph does not hold its
	// assemble message now (a later phase, or a mode with none: Skirmish's 0x0D76 holds the playing message 0x694 from its
	// root state and counts the whole match on 0x517, so cutting that timer ends the match).
	ErrNotAssembling = errors.New("gamehost: the match is not in its assemble phase")
	// ErrNoModeGraph: the match runs no graph of its game mode (the mode records none, or it failed), so it has no mode entity
	// variables to write.
	ErrNoModeGraph = errors.New("gamehost: the match runs no graph of its game mode")
	// ErrNoModeState: the game mode entity runs no such graph, or the graph has no state at that position.
	ErrNoModeState = errors.New("gamehost: the game mode entity runs no such graph state")
	// ErrUnknownHero: the game server has no such hero.
	ErrUnknownHero = errors.New("gamehost: no such hero")
	// ErrNoRoom: there is no place for a bot in front of the account's hero (a wall, or no floor).
	ErrNoRoom = errors.New("gamehost: no room for a bot in front of the player")
	// ErrTooManyBots: the match takes no more bots now: it has MaxBots, or ErrBotSlotsResting.
	ErrTooManyBots = errors.New("gamehost: the match has as many bots as it takes")
	// ErrBotSlotsResting is an ErrTooManyBots with its reason: the match has fewer than MaxBots bots, but every slot a bot
	// can take is resting after bots that were taken away; one is free again in a while.
	ErrBotSlotsResting = fmt.Errorf("%w: every slot for a bot is resting", ErrTooManyBots)
	// ErrNoBot: no living hero bot is under the crosshair of the account's hero, or the account has none to control.
	ErrNoBot = errors.New("gamehost: no live hero bot is under the crosshair")
	// ErrNoSuchBot: the account spawned no living hero bot that a BotWhich picks (BotTester).
	ErrNoSuchBot = errors.New("gamehost: the account spawned no such living hero bot")
	// ErrNoPuppet: the match does not let a player's input steer a hero bot.
	ErrNoPuppet = errors.New("gamehost: the match does not let a player steer a bot")
	// ErrBotBusy: the bot is already controlled by another player.
	ErrBotBusy = errors.New("gamehost: the bot is already controlled")
	// ErrBotTeam: a relative bot team the host does not know.
	ErrBotTeam = errors.New("gamehost: invalid relative bot team")
	// ErrNoGameEnd: the mode of the account's match has no order that ends it (EndGame), or no result to cancel (CancelMatch).
	ErrNoGameEnd = errors.New("gamehost: the match's mode has no order that ends it")
	// ErrNoDraw: the account's match is a mission, which is won or lost (EndGame).
	ErrNoDraw = errors.New("gamehost: the match's mode knows no draw")
	// ErrOnlyVictory: the account's match is a free-for-all, whose end names the one player who won it (EndGame).
	ErrOnlyVictory = errors.New("gamehost: the match's mode names only the player who won")
)

// Errors of ChangeTeam and ChooseSide.
var (
	// ErrNoTeam: the match has no such team: a free-for-all has none, and a match has teams 0 and 1 only.
	ErrNoTeam = errors.New("gamehost: the match has no such team")
	// ErrNoSides: no team of the match attacks: the Practice Range, deathmatch, Control, and modes that run no graph.
	ErrNoSides = errors.New("gamehost: the match has no attacking and defending team")
	// ErrTeamFull: the team asked for has no free place.
	ErrTeamFull = errors.New("gamehost: the team is full")
)

// GameHost is what the lobby needs of a game server. Every method that returns an error can return
// ErrUnavailable. Methods block until the game server has answered, unless their comment says they do not.
//
// Implementations must be safe for concurrent use. The lobby holds its own locks while it calls, so no
// method may call back into the lobby; the game server reports what happens on Events instead.
type GameHost interface {
	// CreateMatch starts a match for players and returns one Handoff each, in the same order. card is the
	// queue card the match is for (0: none). With MapSpec.Priority a full server cancels other matches for its room, and each
	// sends its Cancelled; ErrAtCapacity then means that no match could be cancelled for it.
	CreateMatch(ctx context.Context, m MapSpec, players []PlayerSpec, card uint64) ([]Handoff, error)

	// JoinMatch adds players to a match that is on, and returns one Handoff each, in order. It returns
	// ErrMatchEnded when the match is over and ErrMatchFull when it has no seat left for them; then none of them joins.
	JoinMatch(ctx context.Context, id MatchID, players []PlayerSpec) ([]Handoff, error)

	// OpenMatches lists the queue card's matches that still have free places, oldest first.
	OpenMatches(ctx context.Context, card uint64) ([]RoomInfo, error)

	// Lineup lists the players still in a match; empty when the match is unknown.
	Lineup(ctx context.Context, id MatchID) ([]LineupEntry, error)

	// PlayerOf returns the account's player in a match it has not left, or nil.
	PlayerOf(ctx context.Context, account uint64) (*PlayerInfo, error)

	// Elsewhere returns the account's player in a match other than id that it has not left (for example
	// the Practice Range it plays while its queue match pops), or nil.
	Elsewhere(ctx context.Context, account uint64, id MatchID) (*PlayerInfo, error)

	// TakeOut takes a player out of its match from the server side: a connected game goes back to the menu
	// and a game that has not connected leaves the match now. It returns what happened, for the log.
	TakeOut(ctx context.Context, account uint64, id MatchID, reason string) (string, error)

	// GoingHome reports whether the server took the player out of its match (TakeOut, SendHome).
	GoingHome(ctx context.Context, account uint64, id MatchID) (bool, error)

	// NotifySafeLeave tells the still-connected teammates listed in recipients of a ranked departure.
	// It returns the accounts told, or none if the match is over or the departed player is back.
	NotifySafeLeave(ctx context.Context, match MatchID, departed uint64, team int, recipients []uint64) ([]uint64, error)

	// SwitchHero changes the hero of a player in a match. It reports whether the player was found. An NPC has its stats of the
	// difficulty, when one is given.
	SwitchHero(ctx context.Context, account, hero uint64, difficulty ...Difficulty) (bool, error)

	// ChangeTeam moves a connected player to team 0 or 1 of its match at once, the test command .team1 and .team2: a living
	// hero comes back in the new team's spawn room, a dead one respawns there. ErrNotPlaying, ErrNoTeam, ErrTeamFull.
	ChangeTeam(ctx context.Context, account uint64, team int) error

	// ChooseSide moves a player to the team that attacks or defends now, at once: its hero, alive or dead, appears next at the
	// new team's spawn. ErrTeamFull, ErrNoSides, ErrNotPlaying.
	ChooseSide(ctx context.Context, account uint64, side Side) (SideChoice, error)

	// SendHome sends one player's game back to the menu and reports how many games were told.
	SendHome(ctx context.Context, account uint64) (int, error)

	// SendAllHome does the same for every game.
	SendAllHome(ctx context.Context) (int, error)

	// SkinChanged tells the game server the player equipped a new skin for a hero. It reports whether a
	// player in a match plays that hero and got it. Fire and forget: the caller may ignore the result.
	SkinChanged(ctx context.Context, account, hero uint64, skin Skin) (bool, error)

	// ReleaseHandoff gives up a handoff whose player will not connect (its seat is free again).
	ReleaseHandoff(ctx context.Context, conn uint64) error

	// Snapshot lists the matches for the dashboard.
	Snapshot(ctx context.Context) ([]MatchSnapshot, error)

	// Info says where games are sent to. The answer does not change while the game server runs, so callers
	// may keep it.
	Info(ctx context.Context) (HostInfo, error)

	// The test commands. They reach the game server only from the local admin surface and from the chat of a
	// player the lobby allows them; each fails with ErrNotPlaying when the account's game is in no match, and with
	// ErrNoTests when its match takes none.

	// FillUltimate sets the ultimate charge of the account's hero to share of its cost (1: full) and returns the
	// charge it has then. ErrShare, ErrNoUltimate, ErrDead.
	FillUltimate(ctx context.Context, account uint64, share float64) (Ultimate, error)

	// HealPlayer raises the pools of the account's living hero to share of their maximum. ErrShare, ErrDead.
	HealPlayer(ctx context.Context, account uint64, share float64) (Health, error)

	// ToggleBoost puts a boost on the account's player, or on the player of its match with the name, until it is called again.
	// ErrNoPlayer; ErrRanked in a competitive match.
	ToggleBoost(ctx context.Context, account uint64, boost Boost, name string) (Boosted, error)

	// SetRemainingTime sets how many seconds the running phase has left, in the timer the mode's graph counts
	// down. ErrSeconds, ErrNoPhaseTimer; with PhaseOptions.Assemble also ErrNotAssembling.
	SetRemainingTime(ctx context.Context, account uint64, seconds float64, options ...PhaseOptions) (PhaseTime, error)

	// EndGame ends the account's match, the whole of it, for the account's team: the mode's graph names the winner and plays the
	// end, and the results are filed. ErrMatchEnded when it is over already, ErrNoTeam for a spectator's victory or defeat,
	// ErrNoGameEnd, ErrNoDraw, ErrOnlyVictory.
	EndGame(ctx context.Context, account uint64, end GameEnd) error

	// CancelMatch cancels each match the account has a seat in, its game connected or not: no result, progress or replay of it is
	// kept and every player goes back to the menu. The Cancelled sent for it names cheater. ErrMatchEnded when it is over already,
	// ErrNoGameEnd.
	CancelMatch(ctx context.Context, account, cheater uint64) error

	// SpawnBot puts a bot that plays hero in the account's match, on the other team (BotOptions.Team: the account's own), standing
	// in front of the account's hero: every game sees it as another player's hero, and it holds no connection. It goes with the
	// account's player. With BotOptions.Puppet the account's commands steer it at once (Puppet). ErrUnknownHero, ErrNoRoom,
	// ErrTooManyBots, ErrBotSlotsResting, ErrBotTeam, ErrDead.
	SpawnBot(ctx context.Context, account, hero uint64, options ...BotOptions) (Bot, error)

	// Puppet takes control of the hero bot under the crosshair of the account's hero, or gives the control back when the account
	// steers one. The account's own hero stays where it is, frozen. ErrNoBot, ErrBotBusy, ErrDead.
	Puppet(ctx context.Context, account uint64) (Puppeting, error)

	// RemoveBot takes away the bot the account steers, or else the hero bot under its crosshair, and returns it. ErrNoBot,
	// ErrBotBusy.
	RemoveBot(ctx context.Context, account uint64) (Bot, error)

	// RemoveBots takes the bots the account spawned out of its match and returns how many there were.
	RemoveBots(ctx context.Context, account uint64) (int, error)

	// Events delivers Joined and Left, in the order they happened. The channel is closed when the host is.
	// The lobby must keep reading it.
	Events() <-chan Event
}

// ErrRestartElsewhere is a RestartMatch on another map or in another mode than the match's.
var ErrRestartElsewhere = errors.New("gamehost: a match cannot be made again in place on another map or in another mode")

// CustomHost is what a custom game room needs of a game server beyond GameHost: the room's controls while its match is
// on. A game server that does not implement it yet (the in-match side is lane cg2) makes those controls answer with
// ErrNoCustom, logged by the lobby.
type CustomHost interface {
	// SetAI gives a custom game's match the AI players its room has now (the room's Add AI, Remove and moves while the
	// match is on): the new ones join, the ones not listed leave, and one listed on another team goes to it. It returns
	// ErrMatchEnded when the match is unknown; a match that is not a custom game's ignores it.
	SetAI(ctx context.Context, match MatchID, ai []AISpec) error
	// StartGameMode starts the countdown of a custom game's match that waits for a player on each team (Start Game
	// Mode). It returns ErrMatchEnded when the match is unknown; a match that does not wait ignores it.
	StartGameMode(ctx context.Context, id MatchID) error
	// EndMatch ends a custom game's match now with no winner (End Match): it finishes as one its rules ended does
	// (Finished). It returns ErrMatchEnded when the match is unknown; a match that is not a custom game's ignores it.
	EndMatch(ctx context.Context, id MatchID) error
	// RestartMatch makes the match again from m, under the same id (Restart in a custom game): the players of the match
	// that players names stay in it with their new specs, and their games stay connected, not sent to the menu; one it
	// does not name goes to the menu. It returns ErrMatchEnded when the match is unknown and ErrRestartElsewhere when m is
	// on another map or in another mode, which the games cannot have without loading it.
	RestartMatch(ctx context.Context, id MatchID, m MapSpec, players []PlayerSpec) error
}

// ErrNoCustom: the game server runs no custom game controls (it is no CustomHost).
var ErrNoCustom = errors.New("gamehost: the game server runs no custom game controls")

// Custom is the host's custom game controls, or ErrNoCustom.
func Custom(h GameHost) (CustomHost, error) {
	if c, ok := h.(CustomHost); ok {
		return c, nil
	}
	return nil, ErrNoCustom
}
