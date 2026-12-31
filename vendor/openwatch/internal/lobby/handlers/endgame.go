// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/tasks"
)

// .endgame [victory|defeat|draw|cheat] ends the whole match of the player who types it: won or lost by that player's team, drawn,
// or cancelled as for a cheater. A ban or a suspension cancels the match of the player it names the same way (the account acts).

const endGameUsage = "Use .endgame victory, .endgame defeat, .endgame draw or .endgame cheat. It is a draw with nothing after it."

// rankedCheater is 36313 {+0x78 the cheater's account id}: the client keeps the id until the player closes the dialog, and its menu (graph 0x134 n55, n54, n56) shows the text 07C/C57D "Our systems detected cheating..." for any id but 0.
// So it is sent at once, with the player still in the match.
const rankedCheater = 36313

func endGameCommand(ctx context.Context, sess *lobby.Session, rest string) answer {
	s, account := sess.Server, sess.Account().ID
	if strings.EqualFold(rest, "cheat") {
		// The dialog names no one, but the id must not be 0: the server's own bot stands for nobody.
		switch err := s.Game.CancelMatch(ctx, account, s.Accounts.Bot.ID); {
		case err == nil:
			return answer{"The match is cancelled: it counts for nobody still in it, and everyone goes back to the menu.", commandDone}
		case errors.Is(err, gamehost.ErrNoGameEnd):
			return answer{"The Practice Range and the Tutorial have no result to cancel.", commandRefused}
		default:
			return endGameRefusal(err)
		}
	}
	end, ok := gamehost.ParseGameEnd(rest)
	if !ok {
		return answer{endGameUsage, commandUsage}
	}
	switch err := s.Game.EndGame(ctx, account, end); {
	case err == nil:
		return answer{fmt.Sprintf("The match ends now: %s.", end), commandDone}
	case errors.Is(err, gamehost.ErrNoDraw):
		return answer{"A mission is won or lost: use .endgame victory or .endgame defeat.", commandRefused}
	case errors.Is(err, gamehost.ErrOnlyVictory):
		return answer{"A free-for-all ends with the player who won it: use .endgame victory.", commandRefused}
	case errors.Is(err, gamehost.ErrNoTeam):
		return answer{"You are on no team: use .endgame draw.", commandRefused}
	case errors.Is(err, gamehost.ErrNoGameEnd):
		return answer{"This mode has no way to end its match by a command.", commandRefused}
	default:
		return endGameRefusal(err)
	}
}

func endGameRefusal(err error) answer {
	if errors.Is(err, gamehost.ErrMatchEnded) {
		return answer{"Your match is over already.", commandRefused}
	}
	return testRefusal(err)
}

// abortedForAdmin is what the players of a match that made room for an admin's read. The server's owner chose the words: keep them.
const abortedForAdmin = "This game has been aborted to leave room for an admin session, Sorry!"

// GameCancelled is gamehost.Cancelled: every player of the match is told of the cheater, or that an admin's match got its room, and
// those whose game dropped out of it lose their Rejoin Match with no leave counted. The cheater's ban tells it already. The notice of
// an admin's match goes at once: the client clears its chat's lines only when its lobby connection changes,
// so it is there in the menu too. The caller holds the state lock.
func GameCancelled(s *lobby.Server, ev gamehost.Cancelled) {
	players := ev.Accounts
	for account, drop := range s.Rejoins {
		if drop.Match != ev.Match {
			continue
		}
		delete(s.Rejoins, account)
		hideRejoin(s, account, ev.Match)
		if !slices.Contains(players, account) {
			players = append(players, account)
		}
	}
	for _, account := range players {
		if s.Matchmaker != nil {
			s.Matchmaker.SeatLeft(account, ev.Match, 0) // the notice tells it, not GameLeft
		}
		if account == ev.Cheater {
			continue
		}
		if sess := s.SessionOf(account); sess != nil {
			sendCancelled(sess, ev.Cheater)
		} else {
			s.CancelNotices[account] = ev.Cheater
		}
	}
}

func sendCancelled(sess *lobby.Session, cheater uint64) {
	if cheater == 0 {
		sess.Server.Notice(sess.Account().ID, abortedForAdmin)
		return
	}
	sess.Send(jamgroups.Ranked, rankedCheater, content.Message{"+0x78": jamcodec.ID16(cheater)})
	sess.Logf("[>>>] The match was cancelled for a cheater (%d)", rankedCheater)
}

// cancelNoticeAtLogin tells a player who had no session when its match was cancelled.
func cancelNoticeAtLogin(ctx context.Context, sess *lobby.Session) {
	s := sess.Server
	tasks.Contain(sess, "the notice of a cancelled match", func() {
		s.LockState()
		defer s.UnlockState()
		id := sess.Account().ID
		if cheater, ok := s.CancelNotices[id]; ok && ctx.Err() == nil {
			delete(s.CancelNotices, id)
			sendCancelled(sess, cheater)
		}
	})
}
