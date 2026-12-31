// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
)

const queUsage = "Use .que <uprising, retribution, stormrising, junkensteins or endless> [normal, hard, expert or legendary] [all]. all is All Heroes; without it: Story."

// queModes are the modes .que takes, as they are typed without spaces, with the names of their cards in the queue data. The
// first one that starts with what is typed is meant.
var queModes = []struct{ typed, card, allHeroes string }{
	{"uprising", "Uprising (Story)", "Uprising (All Heroes)"},
	{"retribution", "Retribution (Story)", "Retribution (All Heroes)"},
	{"stormrising", "Storm Rising (Story)", "Storm Rising (All Heroes)"},
	{"junkensteinsrevenge", "Junkenstein's Revenge", ""},
	{"endless", "Junkenstein Endless", ""},
	{"junkensteinendless", "Junkenstein Endless", ""},
	{"junkensteinsendless", "Junkenstein Endless", ""},
}

var queDifficulties = []string{"normal", "hard", "expert", "legendary"}

// queCommand puts the player's group in the queue of a mission's card, as a click on the card does:
// .que <mode> [difficulty] [all].
func queCommand(ctx context.Context, sess *lobby.Session, rest string) answer {
	s := sess.Server
	name, refusal := queCard(rest)
	if name == "" {
		return answer{refusal, commandUsage}
	}
	mm, ok := s.Matchmaker.(*matchmaker.Matchmaker)
	if !ok {
		return noServer
	}
	card, err := mm.FindCard(name)
	if err != nil || !mm.CanHost(card) {
		return answer{fmt.Sprintf("This server cannot host %s.", name), commandRefused}
	}
	if roomParty(s, sess.Account()) != nil {
		return leaveRoomFirst
	}
	switch in, err := s.Game.PlayerOf(ctx, sess.Account().ID); {
	case err != nil:
		return noServer
	case in != nil:
		return answer{"Leave your match first: .leave.", commandRefused}
	}
	party := s.Social.PartyOf(sess.Account())
	size := 0
	for _, member := range party.Members {
		if !member.Virtual {
			size++
		}
	}
	if places := mm.RulesOf(card).Rulesets[0].TeamSizes[0]; size > places {
		return answer{fmt.Sprintf("%s takes %d players, and your group has %d.", name, places, size), commandRefused}
	}
	endPartySearch(sess, party) // the client keeps an entry for each queue it is in
	(&queueHandlers{mm: mm}).enterQueue(sess, jamcodec.Message{"+0x78": queueKey(card)})
	return answer{fmt.Sprintf("Searching %s.", name), commandDone}
}

// queCard is the name of the card .que's text asks for, or "" and why there is none.
func queCard(text string) (name, refusal string) {
	mode, difficulty, all := "", "", false
	for _, word := range strings.Fields(strings.ToLower(text)) {
		switch {
		case word == "all" && !all:
			all = true
		case difficulty == "" && slices.Contains(queDifficulties, word):
			difficulty = word
		default:
			mode += strings.ReplaceAll(word, "'", "")
		}
	}
	if difficulty == "" {
		difficulty = queDifficulties[0]
	}
	for _, m := range queModes {
		if mode == "" || !strings.HasPrefix(m.typed, mode) {
			continue
		}
		name = m.card
		if all {
			name = m.allHeroes
		}
		if name == "" {
			return "", m.card + " has no All Heroes mode: leave out all."
		}
		return name + ": " + strings.ToUpper(difficulty[:1]) + difficulty[1:], ""
	}
	return "", queUsage
}

// queueKey is the key a client's 44100 has for a card: the card, no flags, the PC platform and its pool, for a
// group as for a player alone, as this server's party state (20700) says nothing that makes it another.
func queueKey(card uint64) content.Message {
	return content.Message{
		"+0x0":  content.Message{"+0x0": card, "+0x8": 0, "+0x10": 0, "+0x18": 0},
		"+0x20": 0, "+0x24": content.PCPlatform, "+0x28": content.PCPool,
	}
}
