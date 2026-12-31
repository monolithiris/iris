// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/rewards"
	"openwatch/internal/services"
)

// Chat channels and whispers, and the commands a player types in any chat while in a match: .hero <name> [player] [difficulty] plays
// a hero (or an NPC of the install), or has that player of the match play it, .leave goes back to the menu, .map <map> [mode] [players per team] starts a private match on a map for the player and its group, from the menu
// too (whether the map's scripts work is not promised). The others are test commands: .ult fills the ultimate, .heal the health, .nano [player], .dmgboost,
// .supercharge, .lamp, .nocd, .infult, .infammo and .norecoil keep a boost on until they are used again, .pocket <hero> puts a bodyguard bot
// beside the player, .ally <hero> one that goes its own way, .set.RemainingTime <seconds>
// sets the time the match's phase has left (the timer of the mode's own graph), .bot <hero> [self] [0|1] puts a bot of that hero
// (or of an NPC of the install: .bot list [page] names them; a difficulty gives a mission's unit its stats there) on the other team, or the player's with self, in front of the
// player, and steers it with 1 (.puppet takes the bot under the crosshair, and gives it back; .bot remove takes it away),
// .bots off takes the player's bots away, and .forcemap <name> sets the map every queue plays
// (.forcemap none gives the choice back, .forcemap alone says which map it is), and .team attack|defend|none is the side
// the player plays in the modes with an attacking and a defending team, now and in its next matches, and .team1 and .team2, which
// move the player to that team (team.go). .kick, .silence, .suspend, .ban and .testban act on another player's account, and
// .unsilence, .unsuspend and .unban lift that (moderate.go). .rename, .border and .resetlevels change players' cards (card.go).
// .endgame ends the match (endgame.go), .theme sets everyone's event (theme.go), .que searches a mode for the player's group
// (que.go) and .gmmode marks the player's name (gmmode.go). The commands are for the players the server allows them
// (Server.ChatCommands); from anyone else they are ordinary text. Those players have a chat channel of their own too, the Staff
// room (staff.go). The test switches are no command: only the local admin surface sets them.

const botReply = "%s, I hear you: %s"

func registerChat(s *lobby.Server) {
	s.Social.IsStaff = func(account *accounts.Account) bool { return isStaff(s, account) }
	s.Router.AddFanOut(jamgroups.ChatOut, 21700, chat)
	s.Router.Add(jamgroups.ChatOut, 21701, channelMembers)
	s.Router.Add(jamgroups.ChatOut, 21702, joinGeneral)
	s.Router.Add(jamgroups.ChatOut, 21703, leaveGeneral)
	s.Router.AddFanOut(jamgroups.FriendsOut, 27004, whisper)
}

func chat(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	social := s.Social
	channel := jamcodec.MessageAt(value, "+0x78")
	if channel == nil {
		channel = jamcodec.Message{}
	}
	text := jamcodec.StringAt(value, "+0x90")
	if strings.HasPrefix(text, ".") {
		if handleRedeemCommand(sess, text) {
			return
		}
		if mayUseCommands(sess, text) && matchCommand(sess, text) {
			return
		}
	}
	if !sess.TakeChat(time.Now()) {
		sess.Logf("[chat] %s is over the chat bound, not delivered", sess.Account().Name)
		return
	}
	if silencedLine(sess, channel) {
		return
	}
	text = lobby.CutText(text, s.Settings.ChatMaxRunes)
	if jamcodec.UintAt(channel, "+0x10") == 0 {
		channel = social.General
	}
	var members []*accounts.Account
	if kind, _ := jamcodec.Uint(channel["+0x10"]); kind == services.ChannelTeam {
		channel, members, _ = teamChatNow(sess, channel)
	} else {
		members = social.ChannelMembers(channel)
	}
	if !slices.Contains(members, sess.Account()) {
		sess.Logf("[chat #%v] %s is not in the channel, not delivered", jamcodec.MessageAt(value, "+0x78")["+0x10"], sess.Account().Name)
		return
	}
	if social.IsStaffChannel(channel) && strings.HasPrefix(text, ".") {
		notAStaffCommand(sess, text)
		return
	}
	starred, blocked := readLine(s, text)
	if blocked {
		refuseWords(sess, "chat")
		return
	}
	deliverChat(s, members, channel, sess.Account(), text, starred, int(jamcodec.UintAt(value, "+0xB8")))
	sess.Logf("[chat #%v] %s: %d characters", channel["+0x10"], sess.Account().Name, utf8.RuneCountInString(text))
	bot := s.Accounts.Bot
	if sess.Profile().BotChat && slices.Contains(members, bot) {
		reply := services.ServerLine(fmt.Sprintf(botReply, sess.Account().Name, starred))
		deliver(s, members, reply, bot.ID, sess.Account().ID)
	}
}

// mayUseCommands reports whether the player may run the command: any command for an account the server allows them,
// and the room commands for anyone in a custom game room, where the room's owner sets the teams anyway.
func mayUseCommands(sess *lobby.Session, text string) bool {
	if isStaff(sess.Server, sess.Account()) {
		return true
	}
	command, _, _ := strings.Cut(strings.ToLower(text[1:]), " ")
	return roomCommands[command] && roomParty(sess.Server, sess.Account()) != nil
}

// roomCommands are the commands anyone in a custom game room may use.
var roomCommands = map[string]bool{"team1": true, "team2": true}

// handleRedeemCommand processes ".redeem <CODE>" for any logged-in player (not
// just admins). It never echoes raw code strings into server logs and always
// consumes ".redeem" lines so codes are never leaked to public chat channels.
func handleRedeemCommand(sess *lobby.Session, text string) bool {
	command, rest, _ := strings.Cut(text[1:], " ")
	if !strings.EqualFold(command, "redeem") {
		return false
	}
	reply := func(outcome commandOutcome, msg string) {
		sess.Logf("[chat] command redeem -> %s", outcome)
		sess.Send(jamgroups.ChatIn, 20400, services.ServerLine(msg))
	}
	account := sess.Account()
	if account == nil || !sess.LoggedIn() {
		return true
	}
	code := strings.TrimSpace(rest)
	if code == "" {
		reply(commandUsage, "Use .redeem <CODE> to redeem a reward code.")
		return true
	}
	hooks := rewardsHooksOf(sess.Server)
	if hooks.RedeemCode == nil {
		reply(commandUnavailable, "Reward codes are not enabled on this server.")
		return true
	}
	grants, err := hooks.RedeemCode(account.Name, code)
	if err != nil {
		switch {
		case errors.Is(err, rewards.ErrRateLimited):
			reply(commandRefused, "Too many failed redemption attempts. Please wait a minute and try again.")
		case errors.Is(err, rewards.ErrCodeNotFound):
			reply(commandRefused, "That reward code was not found.")
		case errors.Is(err, rewards.ErrCodeExpired):
			reply(commandRefused, "That reward code has expired.")
		case errors.Is(err, rewards.ErrCodeRevoked):
			reply(commandRefused, "That reward code is no longer active.")
		case errors.Is(err, rewards.ErrCodeLimitReached):
			reply(commandRefused, "That reward code has reached its redemption limit.")
		case errors.Is(err, rewards.ErrAccountLimitReached):
			reply(commandRefused, "You have already redeemed that reward code.")
		default:
			reply(commandUnavailable, "Could not redeem reward code right now.")
		}
		return true
	}

	s := sess.Server
	work := account.Profile.Clone()
	granted := ApplyRewardGrants(s.Content.Collection, work, grants)
	was := *account.Profile
	*account.Profile = *work
	if err := account.Save(); err != nil {
		*account.Profile = was
		if hooks.RollbackRedeem != nil {
			hooks.RollbackRedeem(account.Name, code)
		}
		sess.Warnf("[!] Could not save profile after reward code redemption: %v", err)
		reply(commandUnavailable, "Could not save your reward right now; please try again.")
		return true
	}

	s.PushProfile(account, granted)
	ProfileChanged(s, account.ID)

	summary := grants.Summary(boxTypeName)
	msg := "Reward code redeemed"
	if summary != "" {
		msg += ": " + summary
	}
	msg += "."
	s.Notice(account.ID, msg)
	reply(commandDone, msg)
	return true
}

// ApplyRewardGrants applies non-commercial reward grants to p and returns any
// newly unlocked item GUIDs to announce to the client (24901/24301).
func ApplyRewardGrants(c *content.Collection, p *accounts.Profile, g rewards.Grants) []uint64 {
	p.Credits = addCappedBalance(p.Credits, g.Credits)
	p.CompPoints = addCappedBalance(p.CompPoints, g.CompPoints)
	p.LeagueTokens = addCappedBalance(p.LeagueTokens, g.LeagueTokens)
	if len(g.Boxes) > 0 {
		types := make([]uint32, 0, len(g.Boxes))
		for t := range g.Boxes {
			types = append(types, t)
		}
		slices.Sort(types)
		for _, t := range types {
			if n := g.Boxes[t]; n > 0 {
				p.AddBoxes(int(t), n)
			}
		}
	}
	if len(g.Items) > 0 && c != nil {
		return c.Give(p, g.Items)
	}
	return nil
}

func addCappedBalance(current, delta int) int {
	if delta <= 0 {
		return current
	}
	sum := int64(current) + int64(delta)
	if sum > accounts.MaxBalance {
		return accounts.MaxBalance
	}
	return int(sum)
}

func boxTypeName(boxType uint32) string {
	if kind, ok := catalog.BoxTypeByID(int(boxType)); ok {
		return kind.Name
	}
	return ""
}

// commandOutcome is how a command ended, as the log tells it. The reply to the player can hold what the player typed; the
// outcome never does.
type commandOutcome string

const (
	commandDone        commandOutcome = "done"        // the game server did it
	commandRefused     commandOutcome = "refused"     // the match or the server would not, or there was nothing to do
	commandUsage       commandOutcome = "usage"       // a hero the server does not know, or an option the command does not take
	commandUnavailable commandOutcome = "unavailable" // the game server could not be asked
	commandStarted     commandOutcome = "started"     // it goes on by itself and replies when it ends
)

// answer is a command's reply to the player and how the command ended.
type answer struct {
	reply   string
	outcome commandOutcome
}

// matchCommands are the match commands by name: each runs with the text after the name, trimmed, and gives its answer.
var matchCommands = map[string]func(ctx context.Context, sess *lobby.Session, rest string) answer{
	"hero": heroCommand, "leave": leaveCommand, "map": mapCommand, "ult": ultCommand, "bot": botCommand, "bots": botsCommand, "puppet": puppetCommand,
	"forcemap": forceMapCommand, "set.remainingtime": remainingTimeCommand, "team": teamCommand,
	"team1": teamNumberCommand(0), "team2": teamNumberCommand(1),
	"nano": boostCommand(gamehost.BoostNano, "Nano Boost"), "dmgboost": boostCommand(gamehost.BoostDamage, "The damage boost"),
	"supercharge": boostCommand(gamehost.BoostSupercharge, "The Supercharger"), "lamp": boostCommand(gamehost.BoostLamp, "The Amplification Matrix"),
	"nocd": boostCommand(gamehost.BoostNoCooldown, "No cooldowns"), "infult": boostCommand(gamehost.BoostUltimate, "Infinite ultimate"),
	"infammo": boostCommand(gamehost.BoostAmmo, "Infinite ammo"), "norecoil": recoilCommand,
	"heal": healCommand, "pocket": pocketCommand, "ally": allyCommand,
	"kick": kickCommand, "silence": silenceCommand, "suspend": suspendCommand, "ban": banCommand, "testban": testBanCommand,
	"unsilence":   liftCommand("unsilence", "account.unsilence", "no longer silenced"),
	"unsuspend":   liftCommand("unsuspend", "account.unsuspend", "no longer suspended"),
	"unban":       liftCommand("unban", "account.unban", "no longer banned"),
	"rename":      renameCommand,
	"border":      borderCommand,
	"resetlevels": resetLevelsCommand,
	"endgame":     endGameCommand,
	"theme":       themeCommand,
	"que":         queCommand,
	"gmmode":      gmModeCommand,
}

// matchCommand runs a match command. It returns false when it is not one, so the text goes out as chat. The log has the
// command's name and how it ended, no more: what was typed after the name stays out of it.
func matchCommand(sess *lobby.Session, text string) bool {
	s := sess.Server
	command, rest, _ := strings.Cut(text[1:], " ")
	command = strings.ToLower(command)
	run, ok := matchCommands[command]
	if !ok || s.Game == nil {
		return false
	}
	ctx, cancel := hostContext(sess.Server)
	defer cancel()
	result := run(ctx, sess, strings.TrimSpace(rest))
	sess.Logf("[chat] command %s -> %s", command, result.outcome)
	if result.outcome == commandStarted {
		return true
	}
	sess.Send(jamgroups.ChatIn, 20400, services.ServerLine(result.reply))
	return true
}

var (
	notInMatch = answer{"You are not in a match.", commandRefused}
	noServer   = answer{"The game server is not available.", commandUnavailable}

	leaveRoomFirst = answer{"Leave the custom game first.", commandRefused}
)

// oneHero is the one hero a typed name fits; with none (a zero hero), the answer says so or lists the ones it could be.
func oneHero(s *lobby.Server, name string) (catalog.GameHero, answer) {
	matches := s.GameHeroes.Match(name)
	if len(matches) == 1 {
		return matches[0], answer{}
	}
	if len(matches) == 0 {
		return catalog.GameHero{}, answer{fmt.Sprintf("No hero called '%s'.", name), commandUsage}
	}
	names := make([]string, len(matches))
	for i, hero := range matches {
		names[i] = fmt.Sprintf("%s (%03X)", hero.Name, hero.GUID&0xFFF)
	}
	return catalog.GameHero{}, answer{fmt.Sprintf("'%s' matches: %s. Type more of the name or its GUID.", name, strings.Join(names, ", ")), commandUsage}
}

// forceMapCommand sets or shows the map every queue plays. It is a server-wide choice, so it is for the players the
// server allows the commands, like the others, and it needs no match: it is typed in the menu's chat before a search.
func forceMapCommand(_ context.Context, sess *lobby.Session, rest string) answer {
	mm := sess.Server.Matchmaker
	if mm == nil {
		return noServer
	}
	if rest == "" {
		if name := mm.ForcedMapName(); name != "" {
			return answer{fmt.Sprintf("Every queue plays %s. Type .forcemap none to end that.", name), commandDone}
		}
		return answer{matchmaker.NoForcedMapText + ". Type .forcemap <map> to force one.", commandDone}
	}
	name, err := mm.SetMap(rest)
	switch {
	case err != nil:
		return answer{fmt.Sprintf("%v.", err), commandUsage}
	case name == "":
		return answer{matchmaker.NoForcedMapText + ".", commandDone}
	}
	return answer{fmt.Sprintf("From now on every queue plays %s. Type .forcemap none to end that.", name), commandDone}
}

// teamUsage is how .team is used.
const teamUsage = "Use .team attack, .team defend or .team none."

// teamCommand keeps the side the player asks for and, in a match, moves the player to it. In the menu it counts for the next
// match.
func teamCommand(ctx context.Context, sess *lobby.Session, rest string) answer {
	side, ok := gamehost.ParseSide(rest)
	if !ok {
		return answer{teamUsage, commandUsage}
	}
	sess.Profile().Side = string(side)
	sess.Save()
	if side == gamehost.SideNone {
		return answer{"You ask for no side now: the matchmaker picks your team.", commandDone}
	}
	choice, err := sess.Server.Game.ChooseSide(ctx, sess.Account().ID, side)
	switch {
	case errors.Is(err, gamehost.ErrNotPlaying):
		return answer{fmt.Sprintf("Your next matches put you on the %s side.", side), commandDone}
	case errors.Is(err, gamehost.ErrNoSides):
		return answer{fmt.Sprintf("No team attacks in this match. You get the %s side in your next matches that have one.", side), commandRefused}
	case errors.Is(err, gamehost.ErrTeamFull):
		return answer{fmt.Sprintf("The %s side is full now. You get it in your next matches.", side), commandRefused}
	case err != nil:
		return noServer
	case choice.Pending:
		return answer{fmt.Sprintf("You go to the %s side as soon as the match names its sides.", side), commandDone}
	case !choice.Moved:
		return answer{fmt.Sprintf("You are on the %s side already.", side), commandDone}
	}
	movedTo(sess, choice.Team-1) // SideChoice.Team is 1-based
	return answer{fmt.Sprintf("You play the %s side now, back in your new team's spawn room.", side), commandDone}
}

// lastDifficulty splits a difficulty's name off the end of the text after a command: a hero's name is before it.
func lastDifficulty(text string) (string, gamehost.Difficulty) {
	if at := strings.LastIndexByte(text, ' '); at > 0 {
		if difficulty, ok := gamehost.ParseDifficulty(text[at+1:]); ok {
			return strings.TrimSpace(text[:at]), difficulty
		}
	}
	return text, 0
}

// ofDifficulty is the hero's name with the difficulty asked for; the refusal is for a hero the game gives no stats by difficulty.
func ofDifficulty(hero catalog.GameHero, name string, difficulty gamehost.Difficulty) (string, answer) {
	if difficulty == 0 {
		return name, answer{}
	}
	if !hero.ByDifficulty {
		return "", answer{fmt.Sprintf("The game gives %s no stats by difficulty. Leave out %s.", hero.Name, strings.ToLower(difficulty.String())), commandRefused}
	}
	return fmt.Sprintf("%s (%s)", name, difficulty), answer{}
}

// heroCommand switches the player to a hero, or another player of its match: .hero <hero> [player] [difficulty]. The last word before the
// difficulty is the player when no hero fits the whole text.
func heroCommand(ctx context.Context, sess *lobby.Session, name string) answer {
	s := sess.Server
	name, difficulty := lastDifficulty(name)
	named := ""
	if at := strings.LastIndexByte(name, ' '); at > 0 && len(s.GameHeroes.Match(name)) == 0 {
		name, named = strings.TrimSpace(name[:at]), name[at+1:]
	}
	hero, refusal := oneHero(s, name)
	if hero.GUID == 0 {
		return refusal
	}
	if hero.NoMover {
		return answer{fmt.Sprintf("%s cannot move, so it can only be a bot.", hero.Name), commandRefused}
	}
	plays, refusal := ofDifficulty(hero, hero.Name, difficulty)
	if plays == "" {
		return refusal
	}
	target := sess.Account()
	if named != "" {
		if target, refusal = playerInMatch(ctx, sess, named); target == nil {
			return refusal
		}
	}
	switched, err := s.Game.SwitchHero(ctx, target.ID, hero.GUID, difficulty)
	switch {
	case err != nil:
		return noServer
	case switched && named != "":
		return answer{fmt.Sprintf("%s plays %s now, or from the respawn if dead.", target.Profile.PlayerName, plays), commandDone}
	case named != "":
		return answer{fmt.Sprintf("%s cannot play a hero now.", target.Profile.PlayerName), commandRefused}
	case switched:
		// The game server switches a living hero at once and keeps the pick of a dead one for its respawn; it does not
		// say which it did.
		return answer{fmt.Sprintf("You play %s now, or from your respawn if you are dead.", plays), commandDone}
	}
	return notInMatch
}

// playerInMatch is the player of the admin's match whose name, shown or the account's, starts with the typed text, in any letter
// case; a whole shown name goes before a start. With none or several (nil), the answer says so.
func playerInMatch(ctx context.Context, sess *lobby.Session, typed string) (*accounts.Account, answer) {
	s := sess.Server
	mine, err := s.Game.PlayerOf(ctx, sess.Account().ID)
	if err != nil {
		return nil, noServer
	}
	if mine == nil {
		return nil, notInMatch
	}
	start, _, _ := strings.Cut(strings.ToLower(typed), "#") // a BattleTag's number
	var fits []*accounts.Account
	for _, a := range s.Social.Online() {
		if a.Virtual || !strings.HasPrefix(strings.ToLower(a.Profile.PlayerName), start) && !strings.HasPrefix(strings.ToLower(a.Name), start) {
			continue
		}
		if in, err := s.Game.PlayerOf(ctx, a.ID); err != nil || in == nil || in.Match != mine.Match {
			continue
		}
		if accounts.SameName(a.Profile.PlayerName, start) {
			return a, answer{}
		}
		fits = append(fits, a)
	}
	if len(fits) == 1 {
		return fits[0], answer{}
	}
	if len(fits) == 0 {
		return nil, answer{fmt.Sprintf("No player called '%s' in your match.", typed), commandUsage}
	}
	names := make([]string, len(fits))
	for i, a := range fits {
		names[i] = a.Profile.PlayerName
	}
	slices.Sort(names)
	return nil, answer{fmt.Sprintf("'%s' fits %s. Type more of the name.", typed, strings.Join(names, ", ")), commandUsage}
}

// mapUsage is how .map is used.
const mapUsage = "Use .map <map: name, part of it, initials, short id like 165 or GUID> [mode: GUID like 0x0230000000000014, 14.0C5 or auto] [players per team, 1 to 12]."

// mapCommand loads a map for the player and its group: .map <map> [mode] [players]. The last word is the players per team when
// it is a number from 1 to 12, the word before it (or the last) the mode when it is "auto" or a mode GUID; the rest is
// the map.
func mapCommand(_ context.Context, sess *lobby.Session, text string) answer {
	s := sess.Server
	req, ok := parseMapRequest(text)
	if !ok {
		return answer{mapUsage, commandUsage}
	}
	if s.Matchmaker == nil {
		return noServer
	}
	started, err := s.Matchmaker.PlayMap(sess.MatchPlayer(), req)
	switch {
	case err == nil:
		return answer{"Loading " + started + ".", commandDone}
	case errors.Is(err, matchmaker.ErrInRoom):
		return leaveRoomFirst
	case errors.Is(err, matchmaker.ErrManyMaps):
		return answer{fmt.Sprintf("'%s' could be: %s", req.Map, strings.TrimPrefix(err.Error(), matchmaker.ErrManyMaps.Error()+": ")), commandUsage}
	case errors.Is(err, matchmaker.ErrNoMode):
		return answer{fmt.Sprintf("The server cannot host %s in any mode yet.", started), commandRefused}
	case errors.Is(err, matchmaker.ErrBadRequest):
		return answer{mapUsage, commandUsage}
	case errors.Is(err, matchmaker.ErrGroupTooBig):
		return answer{fmt.Sprintf("Nothing started: %v.", err), commandRefused}
	case errors.Is(err, matchmaker.ErrNotStarted): // of a full server, the line before this one says why (matchmaker.refusalText)
		return answer{fmt.Sprintf("%s did not start.", started), commandRefused}
	}
	return answer{fmt.Sprintf("No map called '%s'.", req.Map), commandUsage}
}

// parseMapRequest splits the text after .map into the map, the mode and the players per team.
func parseMapRequest(text string) (matchmaker.MapRequest, bool) {
	var req matchmaker.MapRequest
	words := strings.Fields(text)
	if len(words) >= 2 {
		if n, err := strconv.Atoi(words[len(words)-1]); err == nil && n >= 1 && n <= matchmaker.MaxMapPlayers {
			req.Players = n
			words = words[:len(words)-1]
		}
	}
	if len(words) >= 2 {
		last := words[len(words)-1]
		if strings.EqualFold(last, "auto") {
			words = words[:len(words)-1]
		} else if mode, ok := matchmaker.ModeGUID(last); ok {
			req.Mode = mode
			words = words[:len(words)-1]
		}
	}
	req.Map = strings.Join(words, " ")
	return req, req.Map != ""
}

func leaveCommand(ctx context.Context, sess *lobby.Session, _ string) answer {
	count, err := sess.Server.Game.SendHome(ctx, sess.Account().ID)
	switch {
	case err != nil:
		return noServer
	case count > 0:
		return answer{"Back to the menu.", commandDone}
	}
	return notInMatch
}

func ultCommand(ctx context.Context, sess *lobby.Session, _ string) answer {
	_, err := sess.Server.Game.FillUltimate(ctx, sess.Account().ID, 1)
	switch {
	case err == nil:
		return answer{"Your ultimate is charged.", commandDone}
	case errors.Is(err, gamehost.ErrNoUltimate):
		return answer{"Your hero has no ultimate the server can charge.", commandRefused}
	case errors.Is(err, gamehost.ErrDead):
		return answer{"You are dead: use .ult after the respawn.", commandRefused}
	}
	return testRefusal(err)
}

// boostCommand puts a boost on the player until it is used again: .nano [player], .dmgboost, .supercharge and .lamp.
func boostCommand(boost gamehost.Boost, title string) func(ctx context.Context, sess *lobby.Session, rest string) answer {
	return func(ctx context.Context, sess *lobby.Session, rest string) answer {
		if boost != gamehost.BoostNano && rest != "" {
			return answer{fmt.Sprintf("Use .%s alone: it is for your own hero.", boost), commandUsage}
		}
		if rest != "" {
			if named := accountNamed(sess.Server, rest); named != nil {
				rest = named.Name // the match knows its players by their accounts' names
			}
		}
		got, err := sess.Server.Game.ToggleBoost(ctx, sess.Account().ID, boost, rest)
		switch {
		case errors.Is(err, gamehost.ErrNoPlayer):
			return answer{fmt.Sprintf("No player called '%s' in your match.", rest), commandUsage}
		case err != nil:
			return testRefusal(err)
		case got.On:
			return answer{fmt.Sprintf("%s is on for %s. Use the command again to take it off.", title, got.Player), commandDone}
		}
		return answer{fmt.Sprintf("%s is off for %s.", title, got.Player), commandDone}
	}
}

// recoilCommand refuses .norecoil in release builds (client memory patching is intentionally excluded from openwatch.dll).
func recoilCommand(_ context.Context, _ *lobby.Session, _ string) answer {
	return answer{".norecoil is disabled in release builds (client memory patching is not shipped in openwatch.dll).", commandRefused}
}

// healCommand fills the health of the player's hero: .heal.
func healCommand(ctx context.Context, sess *lobby.Session, _ string) answer {
	got, err := sess.Server.Game.HealPlayer(ctx, sess.Account().ID, 1)
	if err != nil {
		return testRefusal(err)
	}
	return answer{fmt.Sprintf("Your health is %.0f of %.0f.", got.Total, got.Most), commandDone}
}

// remainingTimeCommand sets how long the match's phase still runs.
func remainingTimeCommand(ctx context.Context, sess *lobby.Session, rest string) answer {
	usage := answer{fmt.Sprintf("Use .set.RemainingTime <seconds>, above 0 and at most %d.", gamehost.MaxPhaseSeconds), commandUsage}
	seconds, err := strconv.ParseFloat(rest, 64)
	if err != nil || !(seconds > 0 && seconds <= gamehost.MaxPhaseSeconds) {
		return usage
	}
	set, err := sess.Server.Game.SetRemainingTime(ctx, sess.Account().ID, seconds)
	switch {
	case err == nil:
		return answer{fmt.Sprintf("The phase has %s seconds left now, and the timer follows.", secondsText(set.Seconds)), commandDone}
	case errors.Is(err, gamehost.ErrSeconds):
		return usage
	case errors.Is(err, gamehost.ErrNoPhaseTimer):
		return answer{"This match has no phase timer to set now.", commandRefused}
	}
	return testRefusal(err)
}

// secondsText writes seconds with as few digits as they need and no exponent.
func secondsText(seconds float64) string { return strconv.FormatFloat(seconds, 'f', -1, 64) }

// botUsage is how .bot is used.
const botUsage = "Use .bot <hero/NPC name, unique prefix, GUID or three hex digits> [self|-self] [difficulty] [0|1]. Default: enemy team; 1 controls the bot. A difficulty (normal, hard, expert, legendary) gives a mission's unit its stats there. Use .bot list for IDs; .bot remove to remove the aimed-at or controlled bot."

// botListSize is how many heroes a page of .bot list names.
const botListSize = 6

// parseBotRequest splits the text after .bot into the hero's words and the options at its end: a trailing 0 or 1 (1: steer
// the bot) after an optional difficulty and self (the player's own team) or -self (the other: the default), in any order. A hero's name
// keeps its own words.
func parseBotRequest(text string) (string, gamehost.BotOptions) {
	words := strings.Fields(text)
	var options gamehost.BotOptions
	if len(words) > 1 && (words[len(words)-1] == "0" || words[len(words)-1] == "1") {
		options.Puppet = words[len(words)-1] == "1"
		words = words[:len(words)-1]
	}
	for len(words) > 1 {
		last := words[len(words)-1]
		if difficulty, ok := gamehost.ParseDifficulty(last); ok {
			options.Difficulty = difficulty
		} else if strings.EqualFold(last, "self") {
			options.Team = gamehost.BotSelf
		} else if !strings.EqualFold(last, "-self") {
			break
		}
		words = words[:len(words)-1]
	}
	return strings.Join(words, " "), options
}

func botCommand(ctx context.Context, sess *lobby.Session, text string) answer {
	s := sess.Server
	words := strings.Fields(text)
	if len(words) > 0 && strings.EqualFold(words[0], "list") {
		return botListAnswer(s.GameHeroes.All(), words[1:])
	}
	if strings.EqualFold(text, "remove") {
		bot, err := s.Game.RemoveBot(ctx, sess.Account().ID)
		if err != nil {
			return testRefusal(err)
		}
		return answer{bot.Name + " removed.", commandDone}
	}
	name, options := parseBotRequest(text)
	if name == "" {
		return answer{botUsage, commandUsage}
	}
	return spawnBot(ctx, sess, name, options)
}

// pocketCommand puts a bot of the hero beside the player as a bodyguard: .pocket <hero> [difficulty].
func pocketCommand(ctx context.Context, sess *lobby.Session, name string) answer {
	if name == "" {
		return answer{"Use .pocket <hero> [difficulty]: an ally that follows you, fights, and heals you first. .bots off takes it away.", commandUsage}
	}
	name, difficulty := lastDifficulty(name)
	return spawnBot(ctx, sess, name, gamehost.BotOptions{Pocket: true, Difficulty: difficulty})
}

// allyCommand puts a bot of the hero in the player's team that goes its own way: .ally <hero> [difficulty].
func allyCommand(ctx context.Context, sess *lobby.Session, name string) answer {
	if name == "" {
		return answer{"Use .ally <hero> [difficulty]: an ally that goes after the enemies and the objective on its own; a support heals first. .bots off takes it away.", commandUsage}
	}
	name, difficulty := lastDifficulty(name)
	return spawnBot(ctx, sess, name, gamehost.BotOptions{Ally: true, Difficulty: difficulty})
}

// spawnBot asks the game server for a bot of the hero the name fits.
func spawnBot(ctx context.Context, sess *lobby.Session, name string, options gamehost.BotOptions) answer {
	s := sess.Server
	hero, refusal := oneHero(s, name)
	if hero.GUID == 0 {
		return refusal
	}
	if (options.Pocket || options.Ally) && hero.NoMover {
		return answer{fmt.Sprintf("%s cannot move, so it cannot come with you.", hero.Name), commandRefused}
	}
	if _, refusal = ofDifficulty(hero, hero.Name, options.Difficulty); refusal.reply != "" {
		return refusal
	}
	bot, err := s.Game.SpawnBot(ctx, sess.Account().ID, hero.GUID, options)
	name, _ = ofDifficulty(hero, bot.Name, options.Difficulty)
	switch {
	case err == nil && options.Pocket:
		return answer{fmt.Sprintf("%s guards you now. .bots off takes it away.", name), commandDone}
	case err == nil && options.Ally:
		return answer{fmt.Sprintf("%s fights for your team now, on its own. .bots off takes it away.", name), commandDone}
	case err == nil:
		team := "the enemy team"
		if options.Team == gamehost.BotSelf {
			team = "your team"
		}
		reply := fmt.Sprintf("%s spawned on %s, in front of you.", name, team)
		if options.Puppet {
			reply += " You control it; use .puppet to return."
		}
		return answer{reply, commandDone}
	case errors.Is(err, gamehost.ErrUnknownHero):
		return answer{fmt.Sprintf("The game server cannot play %s.", hero.Name), commandRefused}
	case errors.Is(err, gamehost.ErrNoRoom):
		return answer{"There is no room for a bot in front of you.", commandRefused}
	case errors.Is(err, gamehost.ErrBotSlotsResting): // before ErrTooManyBots, which it is as well
		return answer{"No slot is free for a bot yet: the slots of bots taken away rest first.", commandRefused}
	case errors.Is(err, gamehost.ErrTooManyBots):
		return answer{fmt.Sprintf("The match takes no more bots (%d at most at once).", gamehost.MaxBots), commandRefused}
	}
	return testRefusal(err)
}

// botListAnswer is a page of the heroes a bot can be, each with the last three hex digits of its GUID that name it.
func botListAnswer(all []catalog.GameHero, args []string) answer {
	page := 1
	if len(args) > 1 {
		return answer{"Use .bot list [page].", commandUsage}
	}
	if len(args) == 1 {
		var err error
		if page, err = strconv.Atoi(args[0]); err != nil {
			return answer{"Use .bot list [page].", commandUsage}
		}
	}
	pages := (len(all) + botListSize - 1) / botListSize
	if page < 1 || page > pages {
		return answer{fmt.Sprintf("Choose .bot list 1 through %d.", pages), commandUsage}
	}
	var names []string
	for _, h := range all[(page-1)*botListSize : min(page*botListSize, len(all))] {
		names = append(names, fmt.Sprintf("%03X %s", h.GUID&0xFFF, h.Name))
	}
	return answer{fmt.Sprintf("Bot catalog %d/%d: %s", page, pages, strings.Join(names, "; ")), commandDone}
}

// puppetCommand takes control of the hero bot under the crosshair, or gives it back.
func puppetCommand(ctx context.Context, sess *lobby.Session, rest string) answer {
	if rest != "" {
		return answer{"Aim at a hero bot and use .puppet. Repeat .puppet to return to your hero.", commandUsage}
	}
	result, err := sess.Server.Game.Puppet(ctx, sess.Account().ID)
	if err != nil {
		return testRefusal(err)
	}
	if result.Active {
		return answer{"You control " + result.Bot.Name + ". Your hero stays frozen; use .puppet to return.", commandDone}
	}
	return answer{"You control your original hero again.", commandDone}
}

func botsCommand(ctx context.Context, sess *lobby.Session, rest string) answer {
	if !strings.EqualFold(rest, "off") {
		return answer{"Use .bots off to take your bots away.", commandUsage}
	}
	count, err := sess.Server.Game.RemoveBots(ctx, sess.Account().ID)
	switch {
	case err != nil:
		return testRefusal(err)
	case count == 0:
		return answer{"You have no bots.", commandRefused}
	case count == 1:
		return answer{"Your bot is gone.", commandDone}
	}
	return answer{fmt.Sprintf("Your %d bots are gone.", count), commandDone}
}

// testRefusal is the answer to a test command the game server refused for a reason every test command shares.
func testRefusal(err error) answer {
	switch {
	case errors.Is(err, gamehost.ErrNoBot):
		return answer{"Aim at a living hero bot first.", commandRefused}
	case errors.Is(err, gamehost.ErrNoPuppet):
		return answer{"This server does not let you steer a bot yet.", commandRefused}
	case errors.Is(err, gamehost.ErrBotBusy):
		return answer{"That bot is already controlled by another player.", commandRefused}
	case errors.Is(err, gamehost.ErrDead):
		return answer{"You need a living hero first.", commandRefused}
	case errors.Is(err, gamehost.ErrBotTeam):
		return answer{botUsage, commandUsage}
	case errors.Is(err, gamehost.ErrNotPlaying):
		return notInMatch
	case errors.Is(err, gamehost.ErrNoTests):
		return answer{"Your match takes no test commands.", commandRefused}
	case errors.Is(err, gamehost.ErrRanked):
		return answer{"Not in a competitive match: it would change everyone's SR.", commandRefused}
	}
	return noServer
}

func deliver(s *lobby.Server, members []*accounts.Account, message jamcodec.Message, senders ...uint64) {
	for _, account := range members {
		if slices.ContainsFunc(senders, func(id uint64) bool { return slices.Contains(account.Profile.Ignored, id) }) {
			continue
		}
		if recipient := s.SessionOf(account.ID); recipient != nil {
			recipient.Send(jamgroups.ChatIn, 20400, message)
		}
	}
}

func channelMembers(sess *lobby.Session, value jamcodec.Message) {
	channel := jamcodec.MessageAt(value, "+0x78")
	if channel == nil {
		channel = jamcodec.Message{}
	}
	sess.Send(jamgroups.ChatIn, 20401, sess.Server.Social.Who(channel, sess.Account()))
	if sess.Server.Social.OwnTag(sess.Account()) != "" {
		sess.SendAll(sess.OwnCard()) // the list has the plain name
	}
}

func joinGeneral(sess *lobby.Session, value jamcodec.Message) {
	social := sess.Server.Social
	if jamcodec.UintAt(value, "+0x78") == services.ChannelGeneral && social.SetGeneral(sess.Account().ID, true) {
		sess.Send(jamgroups.ChatIn, 20402, content.Message{"+0x78": social.General})
	}
}

func leaveGeneral(sess *lobby.Session, value jamcodec.Message) {
	social := sess.Server.Social
	if social.IsGeneralChannel(jamcodec.MessageAt(value, "+0x78")) && social.SetGeneral(sess.Account().ID, false) {
		sess.Send(jamgroups.ChatIn, 20404, content.Message{"+0x78": social.General})
	}
}

// whisper is a Battle.net whisper. 27116 completes the request, and the target gets 27117 {sender, text}. The
// sender's client shows its own line itself, so it gets no copy.
func whisper(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	if !sess.TakeChat(time.Now()) {
		sess.Logf("[whisper] %s is over the chat bound, not delivered", sess.Account().Name)
		return
	}
	text := lobby.CutText(jamcodec.StringAt(value, "+0xA0"), sess.Server.Settings.ChatMaxRunes)
	sess.Send(jamgroups.Friends, 27116, content.Message{"+0x78": jamcodec.UintAt(value, "+0x78"), "+0x80": 0})
	target := whisperTarget(sess, value)
	if target == nil {
		sess.Logf("[<<<] Whisper to an unknown player")
		return
	}
	if silencedWhisper(sess, target) {
		return
	}
	starred, blocked := readLine(s, text)
	if blocked {
		refuseWords(sess, "whisper")
		return
	}
	sess.Logf("[whisper] %s -> %s: %d characters", sess.Account().Name, target.Name, utf8.RuneCountInString(text))
	if target.Virtual {
		if sess.Profile().BotChat && !slices.Contains(sess.Profile().Ignored, target.ID) {
			sess.Send(jamgroups.ChatIn, 20400, services.ServerLine(fmt.Sprintf(botReply, sess.Account().Name, text)))
		}
		return
	}
	if recipient := s.SessionOf(target.ID); recipient != nil && !slices.Contains(target.Profile.Ignored, sess.Account().ID) {
		if starsFor(target.Profile, profanityWhisper) {
			text = starred
		}
		recipient.Send(jamgroups.Friends, 27117, content.Message{"+0x78": jamcodec.ID16(sess.Account().ID), "+0x88": text})
	}
}

// whisperTarget is the first known player in the whisper who is not the sender. Either field may hold the sender.
func whisperTarget(sess *lobby.Session, value jamcodec.Message) *accounts.Account {
	for _, key := range []string{"+0x80", "+0x90"} {
		player := jamcodec.MessageAt(value, key)
		account, _ := sess.Server.Accounts.ByID(jamcodec.UintAt(player, "+0x0"))
		if account != nil && account.ID != sess.Account().ID {
			return account
		}
	}
	return nil
}
