// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"errors"
	"fmt"

	"openwatch/internal/gamehost"
	"openwatch/internal/lobby"
	"openwatch/internal/services"
)

// teamNumberCommand is .team1 (team 0) or .team2 (team 1), after Bogu's team commands (PR #36): the player goes to that team of
// its match, where a living hero comes back in the team's spawn room at once and a dead one at its respawn. It is the numbered
// form of .team attack and .team defend, for the modes that name no sides and for tests that need an enemy or a teammate. A
// player seated in a custom game room also takes a seat of that team in the room, which the room's roster (53002) shows; a
// full team of the room refuses the command before the match is asked.
func teamNumberCommand(team int) func(ctx context.Context, sess *lobby.Session, rest string) answer {
	return func(ctx context.Context, sess *lobby.Session, _ string) answer {
		s := sess.Server
		account := sess.Account().ID
		party := roomOf(sess)
		var seat services.CustomSlot
		if party != nil {
			var free bool
			if seat, free = teamSeat(party.Custom, account, team); !free {
				return answer{fmt.Sprintf("Team %d of the room is full.", team+1), commandRefused}
			}
		}
		err := gamehost.ErrNotPlaying
		if s.Game != nil && (party == nil || party.Custom.Match != [2]int64{}) {
			err = s.Game.ChangeTeam(ctx, account, team)
		}
		switch {
		case errors.Is(err, gamehost.ErrNoTeam):
			return answer{fmt.Sprintf("Your match has no team %d.", team+1), commandRefused}
		case errors.Is(err, gamehost.ErrTeamFull):
			return answer{fmt.Sprintf("Team %d is full in this match.", team+1), commandRefused}
		case errors.Is(err, gamehost.ErrNotPlaying) && party == nil:
			return notInMatch
		case err != nil && !errors.Is(err, gamehost.ErrNotPlaying):
			return noServer
		}
		if err == nil {
			movedTo(sess, team)
		}
		if party != nil {
			party.Custom.Slots[account] = seat
			publishRoster(s, party)
		}
		return answer{teamReply(team, err == nil, party != nil), commandDone}
	}
}

func teamReply(team int, inMatch, inRoom bool) string {
	switch {
	case inMatch && inRoom:
		return fmt.Sprintf("You play on team %d now, and sit on it in the room.", team+1)
	case inMatch:
		return fmt.Sprintf("You play on team %d now.", team+1)
	}
	return fmt.Sprintf("You sit on team %d of the room now.", team+1)
}

// roomOf is the party of the session's player when the player has a seat in the party's custom game room; nil
// otherwise.
func roomOf(sess *lobby.Session) *services.Party {
	party := roomParty(sess.Server, sess.Account())
	if party == nil {
		return nil
	}
	if _, seated := party.Custom.Slots[sess.Account().ID]; !seated {
		return nil
	}
	return party
}

// teamSeat is the seat of the team the account takes in the room: the one it has when it sits on that team already,
// else the team's first free seat. False when the team has no free seat.
func teamSeat(room *services.CustomRoom, account uint64, team int) (services.CustomSlot, bool) {
	if current, seated := room.Slots[account]; seated && current.Section == services.SectionTeams && current.Team == team {
		return current, true
	}
	return room.FreeSlot(services.SectionTeams, team)
}

// startGameMode is Start Game Mode: the owner of a custom game starts its game mode, so that "assemble your team"
// counts down before the teams are full.
func startGameMode(sess *lobby.Session) answer {
	party := editableRoom(sess)
	if party == nil {
		return answer{"Only the owner of a custom game can start its game mode.", commandRefused}
	}
	if party.Custom.Match == [2]int64{} {
		return answer{"Your custom game has no match on: press Start first.", commandRefused}
	}
	ctx, cancel := hostContext(sess.Server)
	defer cancel()
	custom, err := gamehost.Custom(sess.Server.Game)
	if err != nil {
		return answer{"The game server runs no custom game controls yet.", commandRefused}
	}
	if err := custom.StartGameMode(ctx, gamehost.MatchID(party.Custom.Match)); err != nil {
		return answer{"Your custom game's match has ended.", commandRefused}
	}
	return answer{"The game mode starts.", commandDone}
}
