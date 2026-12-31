// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/passwords"
	"openwatch/internal/srp"
)

// accountReply answers the acts that give an account its password.
type accountReply struct {
	Account string `json:"account"`
	Message string `json:"message"`
	Note    string `json:"note"`
}

// newVerifier is srp.NewVerifier; the tests replace it.
var newVerifier = srp.NewVerifier

const maxPasswordBytes = 1024 // srp's own limit

// registerAccountActs registers the acts that make accounts and change their profiles. The acts on password records, bans and
// deletion are in security.go.
func (srv *Server) registerAccountActs(a *admin.Server) {
	a.HandleAudited("account.create", forAccount(srv.createAccount), "name")
	a.HandleAudited("account.password", forAccount(srv.changePassword), "name")
	srv.registerItemActs(a)
	srv.registerCardActs(a)
	a.HandleAudited("account.say", forAccount(func(name string, args map[string]string) (any, error) {
		return srv.tellPlayer(name, args, srv.lobby.Tell, "said")
	}), "name", "text")
	a.HandleAudited("account.notice", forAccount(func(name string, args map[string]string) (any, error) {
		return srv.tellPlayer(name, args, srv.lobby.Notice, "shown")
	}), "name", "text")
	a.HandleAudited("notice.all", func(args map[string]string) (any, error) {
		text, err := noticeText(args)
		if err != nil {
			return nil, err
		}
		srv.lobby.LockState()
		defer srv.lobby.UnlockState()
		return map[string]int{"players": srv.lobby.NoticeAll(text)}, nil
	}, "text")
	a.HandleAudited("account.letter", forAccount(srv.giveLetter), "name", "type")
	a.Handle("account.avoids", forAccount(srv.listAvoids))
	a.HandleAudited("account.unavoid", forAccount(srv.endAvoids), "name", "player")
	a.HandleAudited("account.silence", forAccount(srv.silence), "name", "until", "reason")
	a.HandleAudited("account.unsilence", forAccount(func(name string, _ map[string]string) (any, error) {
		_, err := srv.changeProfile(name, func(p *accounts.Profile) ([]uint64, error) {
			p.SilencedUntil, p.SilenceReason = 0, ""
			return nil, nil
		})
		return answer("unsilenced", err)
	}), "name")
	a.HandleAudited("account.comp-suspend", forAccount(srv.suspendFromCompetitive), "name", "until")
	a.HandleAudited("account.comp-unsuspend", forAccount(func(name string, _ map[string]string) (any, error) {
		_, err := srv.changeProfile(name, func(p *accounts.Profile) ([]uint64, error) {
			p.CompSuspended, p.CompBanSeason, p.CompLeaves, p.CompCompleted = 0, 0, 0, 0
			return nil, nil
		})
		return answer("the competitive suspension and ban are lifted, and the season's leaves are forgiven", err)
	}), "name")
	a.HandleAudited("account.sr", forAccount(func(name string, args map[string]string) (any, error) {
		queues, sr, err := srArgs(args)
		if err != nil {
			return nil, err
		}
		online, err := srv.setSR(name, queues, sr)
		return answer(profileReply{name, online, fmt.Sprintf("%s now has %d SR in %s", name, sr, strings.Join(queues, ", "))}, err)
	}), "name", "queue", "sr")
	a.HandleAudited("sr.all", srv.setEveryonesSR, "queue", "sr")
}

// profileReply answers a change of one account's profile.
type profileReply struct {
	Account string `json:"account"`
	Online  bool   `json:"online"`
	Message string `json:"message"`
}

// answer is an act's reply, or its error alone.
func answer(reply any, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return reply, nil
}

// changeProfile changes the profile of a known account and shows the change to its client. change gets a copy and returns the
// items to announce as new; when it refuses, or the save fails, the account keeps what it had. The steps in then run after
// the client was sent the change. All of it is under the lobby's state lock.
func (srv *Server) changeProfile(name string, change func(p *accounts.Profile) (announce []uint64, err error),
	then ...func(account *accounts.Account)) (online bool, err error) {
	srv.lobby.LockState()
	defer srv.lobby.UnlockState()
	if err := srv.checkKnown(name); err != nil {
		return false, err
	}
	account, err := srv.lobby.Accounts.Get(name)
	if err != nil {
		return false, err
	}
	work := account.Profile.Clone()
	announce, err := change(work)
	if err != nil {
		return false, err
	}
	if err := keepProfile(account, work); err != nil {
		return false, fmt.Errorf("the profile of %q could not be saved and is unchanged: %w", name, err)
	}
	online = srv.lobby.InLobby(account.Name)
	srv.lobby.PushProfile(account, announce)
	handlers.ProfileChanged(srv.lobby, account.ID) // a level or the items given may earn achievements
	for _, step := range then {
		step(account)
	}
	return online, nil
}

// keepProfile makes work the account's live profile and saves it. Sessions hold the pointer, so the content moves; when the
// save fails the former content comes back, and memory and file agree.
func keepProfile(account *accounts.Account, work *accounts.Profile) error {
	before := *account.Profile
	*account.Profile = *work
	err := account.Save()
	if err != nil {
		*account.Profile = before
	}
	return err
}

// takePassword takes the password out of the request, so that nothing after it can show it. The caller clears the result.
func takePassword(args map[string]string) []byte {
	password := []byte(args["password"])
	delete(args, "password")
	return password
}

func verifierOf(name string, password []byte) (srp.Verifier, error) {
	if len(password) == 0 || len(password) > maxPasswordBytes {
		return srp.Verifier{}, fmt.Errorf("the password must be 1 to %d bytes long", maxPasswordBytes)
	}
	v, err := newVerifier(rand.Reader, name, password, srp.DefaultIterations)
	if err != nil {
		return srp.Verifier{}, fmt.Errorf("the password is refused: %w", err)
	}
	return v, nil
}

// nameFree refuses a name that is banned or has a password in some spelling.
func (srv *Server) nameFree(name string) error {
	store := srv.security.passwords
	if store.BannedAnySpelling(name) {
		return fmt.Errorf("the account %q is banned: account.unban lifts the ban, account.delete frees the name", name)
	}
	if taken := store.Spellings(name); len(taken) > 0 {
		return fmt.Errorf("the account %q has a password already: account.password changes it", taken[0])
	}
	return nil
}

func (srv *Server) createAccount(name string, args map[string]string) (any, error) {
	password := takePassword(args)
	defer clear(password)
	if strings.TrimSpace(name) != name {
		return nil, fmt.Errorf("the name %q has spaces round it", name)
	}
	if err := srv.nameFree(name); err != nil {
		return nil, err
	}
	if err := srv.lobby.Accounts.NewAccountName(name); err != nil {
		return nil, err
	}
	v, err := verifierOf(name, password)
	if err != nil {
		return nil, err
	}
	// The verifier takes long enough for a player to sign up under the name meanwhile.
	if err := srv.nameFree(name); err != nil {
		return nil, err
	}
	if err := srv.openAccount(name); err != nil {
		return nil, err
	}
	if err := srv.security.passwords.SetVerifier(name, v); err != nil {
		return nil, fmt.Errorf("the account %q is not made, its password could not be written: %w", name, err)
	}
	return accountReply{name, fmt.Sprintf("the account %s is made", name),
		"Nobody is connected as it yet: it signs in with this name and password."}, nil
}

// openAccount gives a name its profile: the one saved from before, or a copy of the template.
func (srv *Server) openAccount(name string) error {
	srv.lobby.LockState()
	defer srv.lobby.UnlockState()
	_, err := srv.lobby.Accounts.Get(name)
	return err
}

func (srv *Server) changePassword(name string, args map[string]string) (any, error) {
	password := takePassword(args)
	defer clear(password)
	store := srv.security.passwords
	if !store.Known(name) {
		if other := store.Spellings(name); len(other) > 0 {
			return nil, fmt.Errorf("no password belongs to %q, but one to %q: write the name so", name, other[0])
		}
		return nil, fmt.Errorf("no account called %q has a password: account.create makes one", name)
	}
	v, err := verifierOf(name, password)
	if err != nil {
		return nil, err
	}
	if err := store.SetVerifier(name, v); err != nil {
		return nil, fmt.Errorf("the password of %q is unchanged, the new one could not be written: %w", name, err)
	}
	return accountReply{name, "the password is set; " + srv.kick(name, guidname.TextKickedByAdmin),
		"The account signs in again with the new password."}, nil
}

// tellPlayer shows the text to one connected player and answers with done.
func (srv *Server) tellPlayer(name string, args map[string]string, show func(id uint64, text string) bool, done string) (any, error) {
	text, err := noticeText(args)
	if err != nil {
		return nil, err
	}
	srv.lobby.LockState()
	defer srv.lobby.UnlockState()
	if !show(accounts.ID(name), text) {
		return nil, fmt.Errorf("%s is not in the lobby", name)
	}
	return done, nil
}

// noticeText is the text that a player is shown.
func noticeText(args map[string]string) (string, error) {
	text := strings.TrimSpace(args["text"])
	if text == "" {
		return "", errors.New("nothing to show: give text")
	}
	return text, nil
}

func (srv *Server) giveLetter(name string, args map[string]string) (any, error) {
	letter, ok := content.LetterTypeNamed(strings.TrimSpace(args["type"]))
	if !ok {
		return nil, fmt.Errorf("no letter is called %q: %s", args["type"], letterNames())
	}
	var id uint64
	online, err := srv.changeProfile(name, func(p *accounts.Profile) (_ []uint64, err error) {
		id, err = p.AddLetter(letter.Index, time.Now())
		return nil, err
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"account": name, "online": online, "id": id,
		"note": "The client shows the letter at its next login, and at each one after it until the player presses its OK."}, nil
}

// letterNames lists the letters account.letter gives.
func letterNames() string {
	names := make([]string, len(content.LetterTypes))
	for i, t := range content.LetterTypes {
		names[i] = t.Name
	}
	return strings.Join(names, ", ")
}

func (srv *Server) listAvoids(name string, _ map[string]string) (any, error) {
	srv.lobby.LockState()
	defer srv.lobby.UnlockState()
	if err := srv.checkKnown(name); err != nil {
		return nil, err
	}
	p, err := srv.lobby.Accounts.ProfileOf(name)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	return map[string]any{"account": name, "avoids": someAvoids(p.ActiveAvoids(now)), "avoided_by": someAvoids(p.Avoiders(now))}, nil
}

// someAvoids is the list with [] for none in JSON.
func someAvoids(list []accounts.Avoid) []accounts.Avoid { return append([]accounts.Avoid{}, list...) }

func (srv *Server) endAvoids(name string, args map[string]string) (any, error) {
	player := strings.TrimSpace(args["player"])
	ended := 0
	_, err := srv.changeProfile(name, func(p *accounts.Profile) ([]uint64, error) {
		for _, a := range p.ActiveAvoids(time.Now()) {
			if player == "" || accounts.SameName(a.Name, player) {
				p.RemoveAvoid(a.Name)
				ended++
			}
		}
		return nil, nil
	}, func(account *accounts.Account) { handlers.AvoidsChanged(srv.lobby, account.ID) })
	if err != nil {
		return nil, err
	}
	return map[string]any{"account": name, "ended": ended}, nil
}

func (srv *Server) silence(name string, args map[string]string) (any, error) {
	until, err := silenceArg(args["until"])
	if err != nil {
		return nil, err
	}
	reason, err := reasonArg(args["reason"])
	if err != nil {
		return nil, err
	}
	reply := profileReply{Account: name}
	reply.Online, err = srv.changeProfile(name, func(p *accounts.Profile) ([]uint64, error) {
		p.SilencedUntil, p.SilenceReason = until, reason
		return nil, nil
	}, func(account *accounts.Account) {
		handlers.Silenced(srv.lobby, account)
		reply.Message = handlers.SilenceText(account.Profile, time.Now())
	})
	return answer(reply, err)
}

// silenceArg reads how long a silence lasts, as the Unix time it ends: permanent (accounts.Forever), or a time from now as
// durationArg reads it.
func silenceArg(text string) (int64, error) {
	if word(text) == "permanent" {
		return accounts.Forever, nil
	}
	d, err := durationArg(text)
	if err != nil {
		return 0, fmt.Errorf("%w, or permanent", err)
	}
	return time.Now().Add(d).Unix(), nil
}

// reasonArg reads the admin's reason of a sanction, "" for none.
func reasonArg(text string) (string, error) {
	reason := strings.TrimSpace(text)
	if len(reason) > passwords.MaxReasonLen || !utf8.ValidString(reason) {
		return "", fmt.Errorf("the reason must be at most %d bytes of valid UTF-8", passwords.MaxReasonLen)
	}
	return reason, nil
}

func (srv *Server) suspendFromCompetitive(name string, args map[string]string) (any, error) {
	season := srv.lobby.Content.Ranked.Current().Number
	forSeason := word(args["until"]) == "season"
	now := time.Now()
	var until time.Time
	if !forSeason {
		length, err := durationArg(args["until"])
		if err != nil {
			return nil, fmt.Errorf("%w, or season", err)
		}
		until = now.Add(length)
	}
	reply := profileReply{Account: name}
	online, err := srv.changeProfile(name, func(p *accounts.Profile) ([]uint64, error) {
		other := ""
		if forSeason {
			if p.CompSuspended > now.Unix() {
				other = "; its suspension until " + utcMinute(time.Unix(p.CompSuspended, 0)) + " stays"
			}
			p.CompBanSeason = season
			reply.Message = fmt.Sprintf("%s is banned from competitive play for season %d", name, season)
		} else {
			if p.CompBanSeason == season {
				other = fmt.Sprintf("; its ban for season %d stays", season)
			}
			p.CompSuspended = until.Unix()
			reply.Message = fmt.Sprintf("%s is suspended from competitive play until %s", name, utcMinute(until))
		}
		reply.Message += other
		return nil, nil
	})
	reply.Online = online
	return answer(reply, err)
}

func utcMinute(t time.Time) string { return t.UTC().Format("2006-01-02 15:04 MST") }

func (srv *Server) setEveryonesSR(args map[string]string) (any, error) {
	queues, sr, err := srArgs(args)
	if err != nil {
		return nil, err
	}
	names := srv.lobby.Accounts.AllSaved()
	updated, err := setEach(names, func(name string) error {
		_, err := srv.setSR(name, queues, sr)
		return err
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"accounts": len(names), "updated": append([]string{}, updated...),
		"message": fmt.Sprintf("%d accounts now have %d SR in %s", len(names), sr, strings.Join(queues, ", "))}, nil
}

// setEach runs set on each name in order and stops at the first that fails. It returns the names set before it; the error
// names the failing account and the accounts already set, which keep their new values (a failed account keeps its old one).
func setEach(names []string, set func(name string) error) (updated []string, err error) {
	for _, name := range names {
		if err := set(name); err != nil {
			done := "none"
			if len(updated) > 0 {
				done = strings.Join(updated, ", ")
			}
			return updated, fmt.Errorf("the account %q: %w (it is unchanged; %d of %d accounts were set before it: %s)", name, err,
				len(updated), len(names), done)
		}
		updated = append(updated, name)
	}
	return updated, nil
}

// srArgs reads account.sr's and sr.all's queue (a role queue, or all for the four) and SR.
func srArgs(args map[string]string) (queues []string, sr int, err error) {
	queue := word(args["queue"])
	queues = []string{queue}
	if queue == "all" {
		queues = content.RoleQueues
	} else if !slices.Contains(content.RoleQueues, queue) {
		return nil, 0, fmt.Errorf("queue is %q, not tank, damage, support, open or all", args["queue"])
	}
	sr, err = numberArg("sr", args["sr"], 1, content.MaxRating)
	return queues, sr, err
}

// setSR sets an account's SR in the queues (content.Ranked.SetSR); a connected client is sent its competitive state.
func (srv *Server) setSR(name string, queues []string, sr int) (online bool, err error) {
	ranked := srv.lobby.Content.Ranked
	return srv.changeProfile(name, func(p *accounts.Profile) ([]uint64, error) {
		for _, q := range queues {
			ranked.SetSR(p, q, sr)
		}
		return nil, nil
	})
}

// removeAccount moves the profile of a deleted account aside and takes its name out of the other profiles. The act
// account.delete puts the text into its own sentence.
func (srv *Server) removeAccount(name string) (string, error) {
	srv.lobby.LockState()
	defer srv.lobby.UnlockState()
	for code, owner := range srv.lobby.SharedCodes {
		if accounts.SameName(owner, name) {
			delete(srv.lobby.SharedCodes, code)
		}
	}
	aside, err := srv.lobby.Accounts.Remove(name, time.Now())
	if err != nil {
		return "", err
	}
	where := "there was no saved profile"
	if aside != "" {
		where = "its profile is moved aside as " + aside
	}
	friends, err := srv.lobby.Accounts.Unfriend(name)
	if err != nil {
		return "", fmt.Errorf("%s, but its name could not be taken out of every friends list; account.delete again finishes that: %w",
			where, err)
	}
	return fmt.Sprintf("%s and its name is out of %d friends lists", where, friends), nil
}
