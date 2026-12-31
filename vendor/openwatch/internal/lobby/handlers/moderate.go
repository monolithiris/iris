// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/services"
	"openwatch/internal/tasks"
)

// The moderation commands run the account acts of the admin surface on the player they name: .kick, .silence, .suspend,
// .ban and .testban, and .unsilence, .unsuspend and .unban, which lift one. No admin takes one but for a .testban on itself. .rename and .border (card.go)
// follow the same rule: an admin's card is changed by that admin alone.

const (
	kickUsage    = "Use .kick <player>."
	banUsage     = "Use .ban <player> [reason]. It holds until .unban <player>."
	suspendUsage = "Use .suspend <player> <hours> [reason]."
	silenceUsage = "Use .silence <player> <time> [reason]. The time is like 90m, 12h or 7d, or permanent."
)

func kickCommand(_ context.Context, sess *lobby.Session, rest string) answer {
	if rest == "" {
		return answer{kickUsage, commandUsage}
	}
	target := accountNamed(sess.Server, rest)
	if target != nil && sess.Server.SessionOf(target.ID) == nil {
		return answer{target.Name + " is not online.", commandRefused}
	}
	return moderate(sess, target, rest, "account.kick", map[string]string{}, "kicked")
}

func banCommand(_ context.Context, sess *lobby.Session, rest string) answer {
	if rest == "" {
		return answer{banUsage, commandUsage}
	}
	target, name, reason := playerFirst(sess.Server, rest)
	return moderate(sess, target, name, "account.ban", map[string]string{"reason": reason}, "banned until .unban")
}

// suspendCommand counts a bare number as hours; the act reads any other time (90m, 7d).
func suspendCommand(_ context.Context, sess *lobby.Session, rest string) answer {
	target, name, rest := playerFirst(sess.Server, rest)
	until, reason := nextWord(rest)
	if until == "" {
		return answer{suspendUsage, commandUsage}
	}
	if _, err := strconv.Atoi(until); err == nil {
		until += "h"
	}
	return moderate(sess, target, name, "account.suspend", map[string]string{"until": until, "reason": reason}, "suspended for "+until)
}

func silenceCommand(_ context.Context, sess *lobby.Session, rest string) answer {
	target, name, rest := playerFirst(sess.Server, rest)
	until, reason := nextWord(rest)
	if until == "" {
		return answer{silenceUsage, commandUsage}
	}
	done := "silenced for " + until
	if strings.EqualFold(until, "permanent") {
		done = "silenced permanently"
	}
	return moderate(sess, target, name, "account.silence", map[string]string{"until": until, "reason": reason}, done)
}

// testBanCommand bans a player, or the one who types it, for one login.
func testBanCommand(_ context.Context, sess *lobby.Session, rest string) answer {
	if rest == "" {
		rest = sess.Account().Name
	}
	return moderate(sess, accountNamed(sess.Server, rest), rest, "account.testban", map[string]string{}, "banned for one login, as a test")
}

// liftCommand lifts a sanction of the player it names.
func liftCommand(name, act, done string) func(context.Context, *lobby.Session, string) answer {
	return func(_ context.Context, sess *lobby.Session, rest string) answer {
		if rest == "" {
			return answer{"Use ." + name + " <player>.", commandUsage}
		}
		return moderate(sess, accountNamed(sess.Server, rest), rest, act, map[string]string{}, done)
	}
}

// nextWord is the first word of a text and what follows it, trimmed.
func nextWord(text string) (word, rest string) {
	word, rest, _ = strings.Cut(text, " ")
	return word, strings.TrimSpace(rest)
}

// typedBattleTag is the end of a BattleTag (accounts.BattleTag).
var typedBattleTag = regexp.MustCompile(`#\d{4}( |$)`)

// playerFirst is the player a text starts with, the name typed and what follows it. An account made before names lost their spaces may
// have some, so the longest name counts; with no player, the name is the first word.
func playerFirst(s *lobby.Server, text string) (target *accounts.Account, name, rest string) {
	if at := typedBattleTag.FindStringIndex(text); at != nil {
		if target := accountNamed(s, strings.TrimSpace(text[:at[1]])); target != nil {
			return target, text[:at[1]], strings.TrimSpace(text[at[1]:])
		}
	}
	known := map[string]bool{}
	for _, saved := range s.Accounts.AllSaved() {
		known[strings.ToLower(saved)] = true
	}
	for end := len(text); end > 0; end = strings.LastIndexByte(text[:end], ' ') {
		typed := strings.TrimSpace(text[:end])
		if !known[strings.ToLower(typed)] {
			continue // no lookup reads the profiles for the words of a reason
		}
		if target := accountNamed(s, typed); target != nil {
			return target, typed, strings.TrimSpace(text[end:])
		}
	}
	name, rest = nextWord(text)
	return accountNamed(s, name), name, rest
}

// moderate runs an account act on a player; nil is none with the name.
func moderate(sess *lobby.Session, target *accounts.Account, name, act string, args map[string]string, done string) answer {
	s := sess.Server
	if target == nil {
		return answer{fmt.Sprintf("No account is called '%s'.", name), commandUsage}
	}
	if s.ChatCommands(target) && (act != "account.testban" || target != sess.Account()) {
		return answer{target.Name + " is an admin.", commandRefused}
	}
	args["name"] = target.Name
	reply := fmt.Sprintf("%s is %s.", target.Name, done)
	return adminAct(sess, act, args, func() string { return reply }, "Nothing done to "+target.Name)
}

// adminAct runs an act of the admin surface for the admin who typed a command. The act takes the state lock, which the caller
// holds, so it runs on its own goroutine and tells the admin how it ended: done, asked under the lock once the act is over, or failed
// and why.
func adminAct(sess *lobby.Session, act string, args map[string]string, done func() string, failed string) answer {
	s, by := sess.Server, sess.Account()
	if s.AdminAct == nil {
		return answer{"The server takes no admin commands.", commandUnavailable}
	}
	go tasks.Contain(s.Log, "an admin command", func() {
		err := s.AdminAct(by, act, args)
		s.LockState()
		defer s.UnlockState()
		reply := fmt.Sprintf("%s: %v.", failed, err)
		if err == nil {
			reply = done()
		}
		sess.Send(jamgroups.ChatIn, 20400, services.ServerLine(reply))
	})
	return answer{outcome: commandStarted}
}

// accountNamed is the player with a BattleTag or a name, in any letter case; nil for none. The name one player online shows counts
// before an account's, as .rename can make them differ, and the name an offline player shows last.
func accountNamed(s *lobby.Server, name string) *accounts.Account {
	if strings.Contains(name, "#") {
		if a, _ := s.Accounts.Tagged(name); a != nil {
			return a
		}
		return nil
	}
	shown := slices.DeleteFunc(s.Social.Online(), func(a *accounts.Account) bool {
		return a.Virtual || !accounts.SameName(a.Profile.PlayerName, name)
	})
	if len(shown) == 1 {
		return shown[0]
	}
	if a, _ := s.Accounts.ByID(accounts.ID(name)); a != nil && !a.Virtual && accounts.SameName(a.Name, name) {
		return a
	}
	a, _ := s.Accounts.Shown(name, 0)
	return a
}
