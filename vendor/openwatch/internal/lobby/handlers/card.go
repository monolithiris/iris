// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/lobby"
)

const (
	renameUsage      = "Use .rename <player> <new name>. A name has 3 to 12 letters and digits and starts with a letter."
	resetLevelsUsage = "This puts every account, new ones too, at level %d, where Competitive Play opens. Their experience and the borders " +
		"set by .border go. It cannot be undone. Type .resetlevels confirm to do it."
	borderUsage = "Use .border <player> <level> or .border <player> off. The player gets the border of that level and keeps its own level."
)

// renameCommand gives a player another name to show: .rename <player> <new name>, in quotes or not. A player who shows that name
// already gets another one.
func renameCommand(_ context.Context, sess *lobby.Session, rest string) answer {
	s := sess.Server
	target, name, to := playerFirst(s, rest)
	to = strings.Trim(to, `" `)
	if accounts.ValidNewName(to) != nil {
		return answer{renameUsage, commandUsage}
	}
	if refused, no := cardRefused(sess, target, name); no {
		return refused
	}
	if BadName(s, to) {
		return answer{fmt.Sprintf("Nothing done to %s: the new name holds a word this server does not allow in one.", target.Name), commandRefused}
	}
	holder, err := s.Accounts.Shown(to, target.ID)
	if err != nil {
		return answer{fmt.Sprintf("Nothing done to %s: %v.", target.Name, err), commandRefused}
	}
	if holder != nil && s.ChatCommands(holder) {
		return answer{fmt.Sprintf("%s is the name of an admin.", to), commandRefused}
	}
	return adminAct(sess, "account.rename", map[string]string{"name": target.Name, "to": to}, func() string {
		reply := fmt.Sprintf("%s is now %s.", target.Name, target.BattleTag())
		if holder != nil {
			reply += fmt.Sprintf(" %s had that name and is now %s.", holder.Name, holder.BattleTag())
		}
		return reply
	}, "Nothing done to "+target.Name)
}

// borderCommand gives a player the border of a level, or the one of its own level back: .border <player> <level|off>.
func borderCommand(_ context.Context, sess *lobby.Session, rest string) answer {
	target, name, level := playerFirst(sess.Server, rest)
	level = strings.ToLower(level)
	if n, err := strconv.Atoi(level); level != "off" && (err != nil || n < 1 || n > accounts.MaxLevel) {
		return answer{borderUsage, commandUsage}
	}
	if refused, no := cardRefused(sess, target, name); no {
		return refused
	}
	done := fmt.Sprintf("%s has the border of level %s now.", target.Name, level)
	if level == "off" {
		done = fmt.Sprintf("%s has the border of its own level again.", target.Name)
	}
	return adminAct(sess, "account.border", map[string]string{"name": target.Name, "level": level}, func() string { return done },
		"Nothing done to "+target.Name)
}

// resetLevelsCommand puts every account at CompetitiveLevel, so that no one is locked out of Competitive Play: .resetlevels says what it
// does, .resetlevels confirm does it.
func resetLevelsCommand(_ context.Context, sess *lobby.Session, rest string) answer {
	if !strings.EqualFold(rest, "confirm") {
		return answer{fmt.Sprintf(resetLevelsUsage, CompetitiveLevel), commandUsage}
	}
	return adminAct(sess, "level.all", map[string]string{"level": strconv.Itoa(CompetitiveLevel)}, func() string {
		return fmt.Sprintf("Every account goes to level %d now, one after the other. You read here when it is done.", CompetitiveLevel)
	}, "The levels were not reset")
}

// cardRefused is the answer when the admin cannot change a player's card: there is no such player, or it is another admin.
func cardRefused(sess *lobby.Session, target *accounts.Account, name string) (answer, bool) {
	switch {
	case target == nil:
		return answer{fmt.Sprintf("No account is called '%s'.", name), commandUsage}, true
	case target != sess.Account() && sess.Server.ChatCommands(target):
		return answer{target.Name + " is an admin.", commandRefused}, true
	}
	return answer{}, false
}
