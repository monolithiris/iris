// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package progression is what a match changes about a player, in one step: the career, the experience with its levels and
// boxes, the leave history and the achievements. The game server reports facts (gamehost.Result at the game over or a leave,
// gamehost.Progress as a graph meets an achievement's criterion, gamehost.Left as the player leaves); Apply decides what
// they are worth to the profile, and the Outcome says what changed and what the client is to be told. The lobby saves the
// profile once after it and sends only what the Outcome lists (handlers' progression.go).
//
// The order is fixed: the career first, then the experience, levels and boxes, then the leave history and the priority
// passes, then the achievements, which read the career and the level as they stand after the match (a level the match
// gave, or the hundredth win it filed, earns in the same result). Apply does no I/O: the profile, the report and the Context are all
// it reads, with the content's rules and their clock (the achievements' earned time), so a test replays it exactly.
//
// A report is taken once. A result and a leave are kept on the profile by their match (Profile.Reported, bounded), so the
// same report sent again, by a repeat or after a restart, changes nothing. A criterion needs no key: an achievement is
// earned once. The Tutorial's result only marks the Tutorial done, which is the same the second time.
package progression

import (
	"fmt"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamgroups"
)

// Report is one thing a match reported about a player: its result (game over, a leave or the Tutorial), the
// achievement criteria a graph met during the match, or the leave of a queue match before its result; or a change to the
// profile outside a match (OfProfile).
type Report struct {
	Match gamehost.MatchID
	// Result is the player's result of the match (nil for the other two kinds).
	Result *gamehost.Result
	// Criteria are statescript criteria a graph of the match met for the player (gamehost.Progress).
	Criteria               []uint64
	HeroSwitchTrainingDone bool
	// LeftEarly: the player left the match before its result (gamehost.Left); Card is the match's queue card, and a match
	// without one (Practice Range, Tutorial, custom games) is not counted as a leave. Card, Ranked and VersusAI are also the
	// queue mode the criteria were met in (content.QueueMode).
	LeftEarly        bool
	Card             uint64
	Ranked, VersusAI bool
	// Profile: the profile changed outside a match's result (an operator's balance or items, a box opened, a purchase), so
	// what it meets as it stands is judged: its level and its unlocks.
	Profile bool
}

// OfResult is the report of a player's result.
func OfResult(r gamehost.Result) Report { return Report{Match: r.Match, Result: &r} }

// OfProgress is the report of the criteria a match met for a player.
func OfProgress(p gamehost.Progress) Report {
	return Report{Match: p.Match, Criteria: p.Criteria, HeroSwitchTrainingDone: p.HeroSwitchTrainingDone, Card: p.Card, Ranked: p.Ranked, VersusAI: p.VersusAI}
}

// OfProfile is the report of a change to the profile outside a match (its level or unlocks: an operator's balance or items, a
// box opened, a purchase). It earns the achievements the profile meets as it stands and keeps no report key: an
// achievement is earned once.
func OfProfile() Report { return Report{Profile: true} }

// OfLeave is the report of a player leaving a match (counted only when it had no result).
func OfLeave(l gamehost.Left) Report {
	return Report{Match: l.Match, LeftEarly: true, Card: l.Card, Ranked: l.Ranked}
}

// Report keys of Profile.Reported: the match and the kind of report.
const (
	keyResult     = "result" // a result of a match played to its game over
	keyLeaver     = "leaver" // the result of a player who left before the game over
	keyLeave      = "leave"  // the leave counted in the leave history
	keyRankedExit = "ranked-exit"
)

// Resulted reports whether the profile took the player's result of the match played to its game over: leaving it
// afterwards is not leaving early (a leaver's result, Result.Left, is not one).
func Resulted(p *accounts.Profile, m gamehost.MatchID) bool { return p.HasReported(key(m, keyResult)) }

// NoteRankedExit records the competitive departure once.
func NoteRankedExit(p *accounts.Profile, m gamehost.MatchID) bool {
	k := key(m, keyRankedExit)
	if p.HasReported(k) {
		return false
	}
	p.NoteReported(k)
	return true
}

// key is the report key of a match and a kind.
func key(m gamehost.MatchID, kind string) string {
	return fmt.Sprintf("%016X%016X/%s", uint64(m[0]), uint64(m[1]), kind)
}

// Context is what Apply needs to know about the player besides its profile, as it stands at the report.
type Context struct {
	Now     time.Time // the UTC day of the first win and of the custom games' daily limit
	Grouped bool      // a party of two or more: the group bonus
	Custom  bool      // a custom game's match (its room's, a guest's too): no leave history, the custom games' limit
	Friend  bool      // the player's party holds one of its friends
	// PassPool is the priority pass pool a result pays into (content.Pools' key), when Passes: a role queue took the
	// player into the match as All Roles (the matchmaker's PassesEarned).
	PassPool uint64
	Passes   bool
	// Rated is the player's seat as the matchmaker rated it; nil for an unrated match.
	Rated *content.RatedSeat
}

// Outcome is what a report changed and what the client is to be told, in the order the lobby sends it (Messages).
type Outcome struct {
	// Repeat: the report was taken before, nothing changed.
	Repeat bool
	// Changed: the profile changed, so it is saved.
	Changed bool
	// Tutorial: the Tutorial is done now (24300 and 20812 again); TutorialAgain: it was done already.
	Tutorial, TutorialAgain bool
	// Filed: the result's career numbers went into the career, in Category.
	Filed    bool
	Category uint64
	// Paid: experience was paid (24304): Gain after the modifiers, the first win of the day, the summary's notices and its
	// named gains, the level rows the bar fills, the level before, and a box per level gained.
	Paid        bool
	Gain        int
	FirstWin    bool
	Notices     accounts.XPNotices
	Gains       []content.Gain
	Rows        []accounts.LevelRow
	LevelBefore int
	Boxes       []catalog.Box
	// LeaveHistory: a queue match went into the leave history (20813 again); Left says it was left before its result.
	LeaveHistory, Left bool
	// Passes are the priority passes the result earned (58501 again).
	Passes int
	// Earned are the achievements earned and Rewards their rewards given (28002 each, then an unlock each).
	Earned, Rewards []uint64
	// EndorsementChanged is true when RecordMatchMode moved EndorsementLevel from EndorsementBefore to EndorsementAfter.
	EndorsementChanged                  bool
	EndorsementBefore, EndorsementAfter int
	// Rating is what a competitive match changed; its messages go before the progression rows (content.RatingMessages).
	Rated             bool
	Rating            *content.RatingChange
	CompPointsChanged bool
}

// Rules are the content's rules Apply goes by: the career's categories and stat lists, the achievements, and the box a
// level gives. A nil part does nothing: no career files nothing and earns no achievement of a result.
type Rules struct {
	Career       *content.CareerMessages
	Achievements *content.AchievementRules
	Box          int
	Ranked       *content.Ranked
	XPMultiplier float64
}

// New is the rules of the content (nil: none).
func New(c *content.Content) Rules {
	r := Rules{Box: catalog.BoxTypes[0].ID, XPMultiplier: 1}
	if c != nil {
		r.Career, r.Achievements, r.Ranked, r.XPMultiplier = c.Career, c.Achievements, c.Ranked, c.XPMultiplier()
	}
	return r
}

// Apply takes a report into the profile. It changes nothing for a report it took before.
func (r Rules) Apply(p *accounts.Profile, rep Report, ctx Context) Outcome {
	var o Outcome
	switch {
	case rep.HeroSwitchTrainingDone:
		o.Changed = !p.HeroSwitchTrainingDone
		p.HeroSwitchTrainingDone = true
	case rep.Result != nil && rep.Result.Tutorial:
		r.tutorial(p, &o)
	case rep.Result != nil:
		kind := keyResult
		if rep.Result.Left {
			kind = keyLeaver
		}
		k := key(rep.Match, kind)
		if p.HasReported(k) {
			o.Repeat = true
			return o
		}
		r.result(p, *rep.Result, ctx, &o)
		p.NoteReported(k)
		o.Changed = true
	case rep.LeftEarly:
		if rep.Card == 0 {
			return o
		}
		k := key(rep.Match, keyLeave)
		if p.HasReported(key(rep.Match, keyResult)) || p.HasReported(k) {
			o.Repeat = true // left after its result: no leave; or counted already
			return o
		}
		o.EndorsementBefore = p.EndorsementLevel()
		p.RecordMatchMode(true, rep.Ranked)
		o.EndorsementAfter = p.EndorsementLevel()
		o.EndorsementChanged = o.EndorsementAfter != o.EndorsementBefore
		o.LeaveHistory, o.Left = true, true
		p.NoteReported(k)
		o.Changed = true
	case rep.Profile:
		if r.Achievements != nil {
			o.Earned, o.Rewards = r.Achievements.Check(p)
			o.Changed = len(o.Earned) > 0
		}
	case len(rep.Criteria) > 0:
		if r.Achievements != nil {
			o.Earned, o.Rewards = r.Achievements.Apply(p, content.Feats{Criteria: rep.Criteria,
				Mode: content.QueueMode(rep.Card, rep.Ranked, rep.VersusAI)})
			o.Changed = len(o.Earned) > 0
		}
	}
	return o
}

// tutorial marks the Tutorial done (its result, gamehost.Result.Tutorial): both flags of the progression record (24300
// +0x78, +0x79). It gives nothing else: no experience, no match in the leave history, no career (user decision 2026-11-03).
func (r Rules) tutorial(p *accounts.Profile, o *Outcome) {
	if p.TutorialDone && p.TutorialOffered {
		o.TutorialAgain = true
		return
	}
	p.TutorialOffered, p.TutorialDone = true, true
	o.Tutorial, o.Changed = true, true
}

// result takes a match's result: its career numbers into the career of its card's category (none for a match without a card:
// a custom game, the Practice Range), the experience of a match seen to its end with its modifiers (a party's group bonus, a
// custom game's daily limit, a chronic leaver's penalty as the client's own IsChronicLeaver reads the history it holds), a
// box per level gained, the queue match into the leave history as completed with the priority passes its All Roles earned
// (Context.Passes), and then the achievements of the result and of the profile as it now stands. A leaver's result (Left)
// files its career and earns its achievements only: no experience, no passes, and the leave history counts it at the leave
// (OfLeave). A match without a career category (a custom game, the Practice
// Range) earns no achievement of its numbers, as it files no career, but what the profile meets as it stands is judged after
// its experience: a level it gave.
func (r Rules) result(p *accounts.Profile, res gamehost.Result, ctx Context, o *Outcome) {
	if r.Career != nil {
		if category, ok := r.Career.CareerCategory(res.Card, res.Ranked, res.VersusAI); ok {
			r.Career.RecordMatch(p, category, res)
			o.Filed, o.Category = true, category
		}
	}
	if !res.Left && ctx.Rated != nil && r.Ranked != nil {
		pointsBefore := p.CompPoints
		o.Rating, o.Rated = r.Ranked.ApplyMatch(p, *ctx.Rated, res.Outcome), true
		o.CompPointsChanged = p.CompPoints != pointsBefore
	}
	if !res.Left {
		if !res.NoXP {
			day := int(ctx.Now.UTC().Unix() / 86400)
			o.Gain, o.FirstWin = p.MatchXP(accounts.Outcome(res.Outcome), res.Played, day)
			if o.FirstWin {
				p.FirstWinDay = day
				o.Gains = append(o.Gains, content.Gain{Label: guidname.TextFirstWinLabel, Amount: accounts.XPFirstWin})
			}
			chronic := p.ChronicLeaver() // before this match goes into the history: what the client's summary shows
			o.Gain, o.Notices = p.ApplyModifiers(o.Gain, accounts.Modifiers{Grouped: ctx.Grouped, CustomGame: ctx.Custom,
				ChronicLeaver: chronic}, day)
			o.Gain, o.Notices = content.ApplyXPMultiplier(o.Gain, o.Notices, r.XPMultiplier)
		}
		o.LevelBefore = p.Level
		rows, levelUps := p.AddExperience(o.Gain)
		o.Paid, o.Rows = true, rows
		o.Boxes = p.AddBoxes(r.Box, levelUps)
		if !ctx.Custom {
			o.EndorsementBefore = p.EndorsementLevel()
			p.RecordMatchMode(false, res.Ranked)
			o.EndorsementAfter = p.EndorsementLevel()
			o.EndorsementChanged = o.EndorsementAfter != o.EndorsementBefore
			o.LeaveHistory = true
			if ctx.Passes {
				before := content.PassCount(p, ctx.PassPool)
				content.ChangePasses(p, ctx.PassPool, content.PassesFor(accounts.Outcome(res.Outcome)))
				o.Passes = content.PassCount(p, ctx.PassPool) - before
			}
		}
	}
	switch {
	case r.Achievements == nil:
	case o.Filed:
		o.Earned, o.Rewards = r.Achievements.Apply(p, content.Feats{Result: &res, Friend: ctx.Friend,
			Mode: content.QueueMode(res.Card, res.Ranked, res.VersusAI)})
	default:
		o.Earned, o.Rewards = r.Achievements.Check(p)
	}
}

// Messages are what the client is told of an outcome, in this order: the Tutorial's progression record and interface states
// (24300, 20812), the match's progression (24304), the leaver meter (20813), the priority passes (58501), then each
// achievement earned (28002) and each
// reward as an unlock (24301 or 24901). Without content (nil) the messages built from it are left out.
func (o Outcome) Messages(c *content.Content, p *accounts.Profile) []content.Msg {
	var out []content.Msg
	if o.Tutorial && c != nil {
		out = append(out, content.Msg{CRC: jamgroups.ProgressionIn, ID: 24300, Value: c.Collection.Progression(p)},
			content.Msg{CRC: jamgroups.Lobby, ID: 20812, Value: c.Player.UXStates(p)})
	}
	if o.Rating == nil && o.CompPointsChanged {
		out = append(out, content.Msg{CRC: jamgroups.ProgressionIn, ID: 24308, Value: content.Message{"+0x78": p.CompPoints}})
	}
	if o.Paid {
		out = append(out, content.MatchProgression(p, o.Rows, o.Boxes, o.Notices, o.Gains...))
	}
	if o.LeaveHistory {
		out = append(out, content.Msg{CRC: jamgroups.Lobby, ID: 20813, Value: content.LeaverMeter(p)})
	}
	if o.Passes > 0 {
		out = append(out, content.Msg{CRC: jamgroups.Passes, ID: 58501, Value: content.PassCounts(p)})
	}
	for _, id := range o.Earned {
		out = append(out, content.Achieved(p, id))
	}
	for _, g := range o.Rewards {
		if c != nil {
			out = append(out, c.Collection.UnlockGranted(g))
		}
	}
	return out
}
