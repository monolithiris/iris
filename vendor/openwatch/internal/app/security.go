// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
	"openwatch/internal/audit"
	"openwatch/internal/fileutil"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/guid"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/logx"
	"openwatch/internal/passwords"
	"openwatch/internal/paths"
	"openwatch/internal/srp"
)

// security is what guards the server: the password records and the audit log of the admin acts.
type security struct {
	passwords *passwords.Store
	audit     *audit.Log
	auditPath string
	headFile  string
	log       logx.Logger
}

// openSecurity opens the password records and the audit log. The audit log's chain is checked whole and a break
// stops the start; a head that differs from the one kept after the last act is told in the log.
func openSecurity(p paths.Paths, log logx.Logger) (*security, error) {
	if err := os.MkdirAll(p.Local, 0o755); err != nil {
		return nil, err
	}
	if err := privateFolder(p); err != nil {
		return nil, err
	}
	store, err := passwords.Open(p.Passwords, rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("the password records: %w", err)
	}
	behind := audit.WithClockBehind(func(clock, recorded time.Time) {
		log.Warnf("[admin] The clock (%s) is behind the audit log's last entry (%s); the entry keeps the later time",
			clock.UTC().Format(time.RFC3339), recorded.UTC().Format(time.RFC3339))
	})
	l, err := audit.Open(p.AuditLog, behind)
	switch {
	case errors.Is(err, audit.ErrHalfWritten):
		return nil, fmt.Errorf("the audit log's last line is half written: with the server stopped, run openwatch admin repair-audit (%w)", err)
	case errors.Is(err, audit.ErrBusy):
		return nil, fmt.Errorf("another server holds the audit log: %w", err)
	case err != nil:
		return nil, fmt.Errorf("the audit log: %w", err)
	}
	s := &security{passwords: store, audit: l, auditPath: p.AuditLog, headFile: p.AuditHead, log: log}
	s.checkHead()
	return s, nil
}

func (s *security) close() { _ = s.audit.Close() }

// checkOwner is fileutil.CheckOwner; the tests replace it.
var checkOwner = fileutil.CheckOwner

// privateFolder gives the local folder, which holds the admin surface's token, the password records and the audit log,
// an access list of this user alone, and refuses the folder or one of those files when another account owns it (D39).
func privateFolder(p paths.Paths) error {
	if err := checkOwner(p.Local); err != nil {
		return err
	}
	if err := fileutil.MakePrivate(p.Local); err != nil {
		return fmt.Errorf("the folder %s could not be made this user's alone: %w", p.Local, err)
	}
	for _, path := range []string{p.Passwords, p.AuditLog, p.AuditHead, filepath.Join(p.AdminDir, admin.AddressFile)} {
		if err := checkOwner(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func headText(seq uint64, hash string) string { return fmt.Sprintf("%d %s", seq, hash) }

// checkHead compares the audit log's head with the one kept after the last act.
func (s *security) checkHead() {
	seq, hash := s.audit.Head()
	kept, err := os.ReadFile(s.headFile)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if seq != 0 {
			s.log.Warnf("[admin] The audit log holds %d entries and no head was kept after its last act", seq)
		}
	case err != nil:
		s.log.Warnf("[admin] The audit log's kept head could not be read: %v", err)
	case strings.TrimSpace(string(kept)) != headText(seq, hash):
		s.log.Warnf("[admin] The audit log's head (entry %d) is not the one kept after the last act (%s): entries at its end may have been removed or rewritten",
			seq, strings.TrimSpace(string(kept)))
	default:
		s.log.Infof("[admin] The audit log holds %d entries, its chain whole and its head the one kept", seq)
	}
}

// record appends an actor's act to the audit log, before the act runs, and keeps the new head beside it and in the log.
func (s *security) record(actor, act string, args map[string]string) error {
	if _, err := s.audit.Append(actor, act, args); err != nil {
		return err
	}
	seq, hash := s.audit.Head()
	s.log.Infof("[admin] Audit log head: entry %d, %s", seq, hash)
	if err := fileutil.WriteAtomic(s.headFile, []byte(headText(seq, hash)+"\n"), 0o600); err != nil {
		s.log.Warnf("[admin] The audit log's head could not be kept: %v", err)
	}
	return nil
}

// kick ends an account's play on this server, in every spelling of its name: its login sign-ins and streams, its
// lobby session (with the reason the client shows) and its password sessions with their channels. It returns what it
// ended.
func (srv *Server) kick(account string, reason uint64) string {
	signIns := srv.store.Revoke(account)
	streams := srv.emulator.RPC().End(account)
	if srv.joined != nil {
		streams += srv.joined.End(account)
	}
	sessions := 0
	if srv.signon != nil {
		names := srv.security.passwords.Spellings(account)
		if !slices.Contains(names, account) {
			names = append(names, account)
		}
		for _, name := range names {
			sessions += srv.signon.End(name)
		}
	}
	inLobby := func() bool {
		srv.lobby.LockState()
		defer srv.lobby.UnlockState()
		return srv.lobby.KickAccount(accounts.ID(account), reason)
	}()
	text := fmt.Sprintf("ended %d sign-ins, %d login streams and %d password sessions", signIns, streams, sessions)
	if inLobby {
		text += "; the lobby session ended"
	}
	return text
}

// cancelMatch cancels the match the account plays in, for a ban or a suspension; the match's players are told it cheated.
// The caller does not hold the lobby's state lock. It returns what to put before the act's reply, "" for no match cancelled.
func (srv *Server) cancelMatch(name string) string {
	ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
	defer cancel()
	account := accounts.ID(name)
	err := srv.game.CancelMatch(ctx, account, account)
	switch {
	case err == nil:
		return "its match is cancelled; "
	case !errors.Is(err, gamehost.ErrNotPlaying) && !errors.Is(err, gamehost.ErrMatchEnded) && !errors.Is(err, gamehost.ErrNoGameEnd):
		srv.log.Warnf("[admin] The match of %s was not cancelled: %v", name, err)
	}
	return ""
}

// durationArg reads how long a sanction lasts: a number of days ("7d") or a Go duration ("12h", "90m", "1h30m"), more
// than nothing.
func durationArg(text string) (time.Duration, error) {
	text = strings.TrimSpace(text)
	d, err := time.ParseDuration(text)
	if days, ok := strings.CutSuffix(text, "d"); ok {
		var n int64
		n, err = strconv.ParseInt(days, 10, 64)
		d = time.Duration(n) * 24 * time.Hour
		if n > math.MaxInt64/int64(24*time.Hour) {
			err = errors.New("too long")
		}
	}
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("the time is %q, not a number of days (7d) or a duration (12h, 90m)", text)
	}
	return d, nil
}

func argName(args map[string]string) (string, error) {
	name := args["name"]
	if err := accounts.ValidName(name); err != nil {
		return "", err
	}
	return name, nil
}

// registerActs registers the admin acts. Each act that changes something is appended to the audit log before it runs,
// with the arguments named; a verifier or salt never reaches the log.
func (srv *Server) registerActs(a *admin.Server) {
	sec := srv.security
	srv.registerMatchActs(a)
	srv.registerAddonActs(a)
	srv.registerAdminActs(a)
	srv.registerSuspectActs(a)
	srv.registerMapActs(a)
	srv.registerEventActs(a)
	srv.registerArcadeActs(a)
	srv.registerSeasonActs(a)
	srv.registerAccountActs(a)
	srv.registerLevelActs(a)
	srv.registerChallengeActs(a)
	srv.registerLoginActs(a)
	srv.registerIntegrityActs(a)
	srv.registerRewardActs(a)
	a.Handle("changes", func(map[string]string) (any, error) { return srv.changes(), nil })
	a.Handle("acts", func(map[string]string) (any, error) { return actsReply{Acts: a.Acts()}, nil })
	a.Handle("accounts", func(args map[string]string) (any, error) {
		want, err := fieldsArg(args["fields"], accountFieldNames)
		if err != nil {
			return nil, err
		}
		type row struct {
			Name      string `json:"name"`
			Password  bool   `json:"password"`
			Banned    bool   `json:"banned"`
			Suspended string `json:"suspended_until,omitempty"`
			Reason    string `json:"reason,omitempty"`
			Admin     bool   `json:"admin"`
			InLobby   bool   `json:"in_lobby"`
			accountFields
		}
		if len(want) > 0 {
			// the profile of an account that is open is the live one, which its session changes under this lock
			srv.lobby.LockState()
			defer srv.lobby.UnlockState()
		}
		rows := []row{}
		for _, name := range sec.passwords.Names() {
			r := row{Name: name, Password: true, Banned: sec.passwords.Banned(name), Admin: sec.passwords.Admin(name), InLobby: srv.lobby.InLobby(name)}
			if sanction, held := sec.passwords.Sanction(name, time.Now()); held {
				r.Reason = sanction.Reason
				if !sanction.Banned {
					r.Suspended = sanction.Until.UTC().Format(time.RFC3339)
				}
			}
			if len(want) > 0 {
				p, err := srv.lobby.Accounts.ProfileOf(name)
				if err != nil {
					return nil, err
				}
				r.accountFields = profileFields(p, want)
			}
			rows = append(rows, r)
		}
		return rows, nil
	})
	a.HandleAudited("account.set", func(args map[string]string) (any, error) {
		name, err := argName(args)
		if err != nil {
			return nil, err
		}
		v, err := verifierArg(args)
		if err != nil {
			return nil, err
		}
		known := sec.passwords.Known(name)
		spellings := sec.passwords.Spellings(name)
		switch args["new"] {
		case "1":
			if strings.TrimSpace(name) != name {
				return nil, fmt.Errorf("the account name %q may not have leading or trailing spaces", name)
			}
			if known {
				return nil, fmt.Errorf("the account %q has a password already: use account password to change it", name)
			}
			if len(spellings) > 0 {
				return nil, fmt.Errorf("the account %q has a password already (as %q): use account password to change it", name, spellings[0])
			}
			if err := srv.lobby.Accounts.NewAccountName(name); err != nil {
				return nil, err
			}
		case "0":
			if !known {
				return nil, fmt.Errorf("the account %q has no password yet: use account create", name)
			}
		default:
			return nil, fmt.Errorf("new is %q, not 1 or 0", args["new"])
		}
		err = func() error {
			srv.lobby.LockState()
			defer srv.lobby.UnlockState()
			_, err := srv.lobby.Accounts.Get(name)
			return err
		}()
		if err != nil {
			return nil, err
		}
		if err := sec.passwords.SetVerifier(name, v); err != nil {
			return nil, err
		}
		if !known {
			return "the password is set", nil
		}
		// Nothing the old password opened outlives it.
		return "the password is set; " + srv.kick(name, guidname.TextKickedByAdmin), nil
	}, "name", "new")
	a.HandleAudited("account.delete", func(args map[string]string) (any, error) {
		name, err := argName(args)
		if err != nil {
			return nil, err
		}
		keep := false
		switch args["profile"] {
		case "", "remove":
		case "keep":
			keep = true
		default:
			return nil, fmt.Errorf("profile is %q, not keep or remove", args["profile"])
		}
		// The ban is a flag of the password record, so the record's going lifts it with the rest: a name that was banned is
		// free again once its account is deleted. If another spelling holds the record, refuse ErrUnknown instead of
		// reporting a false deletion.
		err = sec.passwords.Delete(name)
		if err != nil {
			if errors.Is(err, passwords.ErrUnknown) && !keep && len(sec.passwords.Spellings(name)) == 0 {
				// No password record under any spelling; allow removing an orphaned profile.
			} else {
				return nil, err
			}
		}
		if err := srv.aim.Forget(name); err != nil {
			srv.log.Warnf("[anti-cheat] the aim book still names the deleted %s: %v", name, err)
		}
		if err := srv.unbarAddresses(name); err != nil {
			return nil, fmt.Errorf("the password record is gone, but the addresses of its ban are still barred: %w", err)
		}
		ended := srv.kick(name, guidname.TextKickedByAdmin)
		if keep {
			return "the password record is deleted, the profile is kept; " + ended, nil
		}
		if others := sec.passwords.Spellings(name); len(others) > 0 {
			return fmt.Sprintf("the password record is deleted, the profile is kept because %q is the same account and has a password; %s", others[0], ended), nil
		}
		removed, err := srv.removeAccount(name)
		if err != nil {
			return nil, fmt.Errorf("the password record is deleted already, but the profile could not be removed: %w", err)
		}
		return fmt.Sprintf("the password record is deleted; %s; %s", removed, ended), nil
	}, "name", "profile")
	a.HandleAudited("account.kick", func(args map[string]string) (any, error) {
		name, err := argName(args)
		if err != nil {
			return nil, err
		}
		return srv.kick(name, guidname.TextKickedByAdmin), nil
	}, "name")
	a.HandleAudited("account.ban", func(args map[string]string) (any, error) {
		name, err := argName(args)
		if err != nil {
			return nil, err
		}
		if err := sec.passwords.SetBanned(name, true, args["reason"]); err != nil {
			return nil, err
		}
		return srv.cancelMatch(name) + srv.kick(name, guidname.TextKickedBanned), nil
	}, "name", "reason")
	a.HandleAudited("account.testban", func(args map[string]string) (any, error) {
		name, err := argName(args)
		if err != nil {
			return nil, err
		}
		if err := srv.locked(func() error { return srv.checkKnown(name) }); err != nil {
			return nil, err
		}
		srv.testBans.Store(accounts.ID(name), true)
		return "banned for one sign-in; " + srv.cancelMatch(name) + srv.kick(name, guidname.TextKickedBanned), nil
	}, "name")
	a.HandleAudited("account.ban-ip", func(args map[string]string) (any, error) {
		name, err := argName(args)
		if err != nil {
			return nil, err
		}
		if err := sec.passwords.SetBanned(name, true, args["reason"]); err != nil {
			return nil, err
		}
		barred, err := srv.barAddresses(name) // before the kick, which ends the sign-ins that tell them
		if err != nil {
			srv.log.Warnf("[signon] The addresses of the banned account %q are not barred: %v", name, err)
		}
		return srv.cancelMatch(name) + srv.kick(name, guidname.TextKickedBanned) + fmt.Sprintf("; %d addresses barred", barred), nil
	}, "name", "reason")
	a.HandleAudited("account.ban-address", func(args map[string]string) (any, error) {
		name, err := argName(args)
		if err != nil {
			return nil, err
		}
		if !sec.passwords.Banned(name) {
			return nil, fmt.Errorf("%q is not banned: account.ban first", name)
		}
		if srv.signon == nil {
			return nil, errors.New("the server takes no password sign-ins")
		}
		return "barred", srv.signon.BarAddress(name, args["address"])
	}, "name") // not the address: the audit log would tie a player's name to it for good
	a.HandleAudited("account.unban", func(args map[string]string) (any, error) {
		name, err := argName(args)
		if err != nil {
			return nil, err
		}
		if err := sec.passwords.SetBanned(name, false, ""); err != nil {
			return nil, err
		}
		return "unbanned", srv.unbarAddresses(name)
	}, "name")
	a.HandleAudited("account.suspend", func(args map[string]string) (any, error) {
		name, err := argName(args)
		if err != nil {
			return nil, err
		}
		length, err := durationArg(args["until"])
		if err != nil {
			return nil, err
		}
		until := time.Now().Add(length)
		if err := sec.passwords.SetSuspended(name, until, args["reason"]); err != nil {
			return nil, err
		}
		return fmt.Sprintf("%s; %s%s", sanctionText(passwords.Sanction{Until: until}), srv.cancelMatch(name), srv.kick(name, guidname.TextKickedSuspended)), nil
	}, "name", "until", "reason")
	a.HandleAudited("account.unsuspend", func(args map[string]string) (any, error) {
		name, err := argName(args)
		if err != nil {
			return nil, err
		}
		return "unsuspended", sec.passwords.SetSuspended(name, time.Time{}, "")
	}, "name")
	a.HandleAudited("account.admin", func(args map[string]string) (any, error) {
		name, err := argName(args)
		if err != nil {
			return nil, err
		}
		on, err := strconv.ParseBool(args["on"])
		if err != nil {
			return nil, fmt.Errorf("on is %q, not true or false", args["on"])
		}
		if err := sec.passwords.SetAdmin(name, on); err != nil {
			return nil, err
		}
		srv.lobby.LockState()
		defer srv.lobby.UnlockState()
		handlers.StaffChanged(srv.lobby, accounts.ID(name))
		return "set", nil
	}, "name", "on")
	a.Handle("switches", func(map[string]string) (any, error) {
		list := srv.switches.List()
		for i := range list {
			if strings.EqualFold(list[i].Name, SignUpSwitch) && list[i].Value != "" {
				list[i].Value = "<set>"
			}
		}
		return list, nil
	})
	a.HandleAuditedRedacted("switch.set", func(args map[string]string) (any, error) {
		if err := srv.switches.Set(args["name"], args["value"]); err != nil {
			return nil, err
		}
		if err := srv.kept.save(); err != nil {
			return nil, fmt.Errorf("set, but not kept for the next start: %w", err)
		}
		return "set", nil
	}, redactSwitchAudit, "name", "value")
	a.HandleAudited("mode-var", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		id, err := strconv.ParseInt(strings.TrimSpace(args["var"]), 0, 32)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("var is %q, not a variable id", args["var"])
		}
		value, err := strconv.ParseFloat(strings.TrimSpace(args["value"]), 64)
		if err != nil {
			return nil, fmt.Errorf("value is %q, not a number", args["value"])
		}
		ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
		defer cancel()
		return srv.game.SetModeVar(ctx, accounts.ID(name), int(id), value)
	}, "account", "var", "value")
	a.HandleAudited("mode-state", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		graph, err := strconv.ParseInt(strings.TrimSpace(args["graph"]), 0, 32)
		if err != nil || graph <= 0 {
			return nil, fmt.Errorf("graph is %q, not a graph index", args["graph"])
		}
		node, err := strconv.ParseInt(strings.TrimSpace(args["node"]), 0, 32)
		if err != nil || node < 0 {
			return nil, fmt.Errorf("node is %q, not a node position", args["node"])
		}
		ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
		defer cancel()
		return srv.game.JumpModeState(ctx, accounts.ID(name), int(graph), int(node))
	}, "account", "graph", "node")
	a.HandleAudited("mode-pass", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		id, err := strconv.ParseInt(strings.TrimSpace(args["var"]), 0, 32)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("var is %q, not a variable id", args["var"])
		}
		ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
		defer cancel()
		return srv.game.PassModeVar(ctx, accounts.ID(name), int(id))
	}, "account", "var")
	a.HandleAudited("ult", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		share := 1.0
		if text := args["share"]; text != "" {
			if share, err = strconv.ParseFloat(text, 64); err != nil {
				return nil, fmt.Errorf("share is %q, not a number", text)
			}
		}
		ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
		defer cancel()
		return srv.game.FillUltimate(ctx, accounts.ID(name), share)
	}, "account", "share")
	a.HandleAudited("player.heal", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		share := 1.0
		if text := strings.TrimSpace(args["share"]); text != "" {
			if share, err = strconv.ParseFloat(text, 64); err != nil {
				return nil, fmt.Errorf("share is %q, not a number", text)
			}
		}
		ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
		defer cancel()
		if strings.TrimSpace(args["bot"]) != "" {
			which, err := gamehost.ParseBotWhich(args["bot"])
			if err != nil {
				return nil, err
			}
			return srv.game.HealBots(ctx, accounts.ID(name), which, share)
		}
		return srv.game.HealPlayer(ctx, accounts.ID(name), share)
	}, "account", "share", "bot")
	a.HandleAudited("player.cooldown", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		button, err := gamehost.ParseAbilityButton(args["button"])
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
		defer cancel()
		return srv.game.ClearCooldowns(ctx, accounts.ID(name), button)
	}, "account", "button")
	a.HandleAudited("hero", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		hero, found := srv.lobby.GameHeroes.Find(args["hero"])
		if !found {
			return nil, fmt.Errorf("no hero is called %q", args["hero"])
		}
		if hero.NoMover {
			return nil, fmt.Errorf("%s cannot move, so it can only be a bot", hero.Name)
		}
		ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
		defer cancel()
		switched, err := srv.game.SwitchHero(ctx, accounts.ID(name), hero.GUID)
		if err != nil {
			return nil, err
		}
		if !switched {
			return nil, fmt.Errorf("%s is not in a match", name)
		}
		return "picked " + hero.Name, nil
	}, "account", "hero")
	a.HandleAudited("bot", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		hero, found := srv.lobby.GameHeroes.Find(args["hero"])
		if !found {
			return nil, fmt.Errorf("no hero is called %q", args["hero"])
		}
		ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
		defer cancel()
		option, err := parseBotOptions(args)
		if err != nil {
			return nil, err
		}
		return srv.game.SpawnBot(ctx, accounts.ID(name), hero.GUID, option)
	}, "account", "hero", "mode", "place")
	a.HandleAudited("bot.press", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		press, err := parseBotPress(args)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
		defer cancel()
		return srv.game.PressBot(ctx, accounts.ID(name), press)
	}, "account", "buttons", "ticks", "bot", "face", "walk")
	a.HandleAudited("bot.ult", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		which, err := gamehost.ParseBotWhich(args["bot"])
		if err != nil {
			return nil, err
		}
		share := 1.0
		if text := strings.TrimSpace(args["share"]); text != "" {
			if share, err = strconv.ParseFloat(text, 64); err != nil {
				return nil, fmt.Errorf("share is %q, not a number", text)
			}
		}
		ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
		defer cancel()
		return srv.game.FillBotUltimate(ctx, accounts.ID(name), which, share)
	}, "account", "bot", "share")
	a.HandleAudited("bot.hurt", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		which, err := gamehost.ParseBotWhich(args["bot"])
		if err != nil {
			return nil, err
		}
		share := 0.5
		if text := strings.TrimSpace(args["share"]); text != "" {
			if share, err = strconv.ParseFloat(text, 64); err != nil {
				return nil, fmt.Errorf("share is %q, not a number", text)
			}
		}
		ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
		defer cancel()
		return srv.game.HurtBots(ctx, accounts.ID(name), which, share)
	}, "account", "share", "bot")
	a.HandleAudited("teleport", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		at, err := parseAt(args["at"])
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
		defer cancel()
		return "moved", srv.game.Teleport(ctx, accounts.ID(name), at)
	}, "account", "at")
	a.HandleAudited("player.face", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		aim, err := parseFaceAim(args)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
		defer cancel()
		return srv.game.Face(ctx, accounts.ID(name), aim)
	}, "account", "yaw", "pitch", "at")
	a.HandleAudited("bot.teleport", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		which, err := gamehost.ParseBotWhich(args["bot"])
		if err != nil {
			return nil, err
		}
		at, err := parseAt(args["at"])
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
		defer cancel()
		return srv.game.TeleportBots(ctx, accounts.ID(name), which, at)
	}, "account", "bot", "at")
	a.HandleAudited("phase-time", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		seconds, err := strconv.ParseFloat(strings.TrimSpace(args["seconds"]), 64)
		if err != nil || !(seconds > 0) {
			return nil, fmt.Errorf("seconds is %q, not a number above 0", args["seconds"])
		}
		ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
		defer cancel()
		var options []gamehost.PhaseOptions
		switch phase := strings.TrimSpace(args["phase"]); phase {
		case "", "any":
		case "assemble":
			options = append(options, gamehost.PhaseOptions{Assemble: true})
		default:
			return nil, fmt.Errorf("phase is %q, not assemble or any", phase)
		}
		return srv.game.SetRemainingTime(ctx, accounts.ID(name), seconds, options...)
	}, "account", "seconds", "phase")
	a.HandleAudited("start", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		mm := srv.lobby.Matchmaker
		if mm == nil {
			return nil, errors.New("the matchmaker is not running")
		}
		req := matchmaker.MapRequest{}
		if text := args["mode"]; text != "" && text != "auto" {
			if req.Mode, err = strconv.ParseUint(strings.TrimPrefix(text, "0x"), 16, 64); err != nil {
				return nil, fmt.Errorf("mode is %q, not a mode GUID", text)
			}
		}
		if text := args["players"]; text != "" {
			if req.Players, err = strconv.Atoi(text); err != nil {
				return nil, fmt.Errorf("players is %q, not a number", text)
			}
		}
		if text := args["card"]; text != "" {
			if req.Card, err = strconv.ParseUint(strings.TrimPrefix(text, "0x"), 16, 64); err != nil {
				return nil, fmt.Errorf("card is %q, not a queue card GUID", text)
			}
		}
		// An operator's change takes the lobby's state lock; the matchmaker's methods run under it.
		srv.lobby.LockState()
		defer srv.lobby.UnlockState()
		return mm.StartFor(accounts.ID(name), args["what"], req)
	}, "account", "what", "mode", "players", "card")
	a.HandleAudited("match.join", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		with, err := argName(map[string]string{"name": args["with"]})
		if err != nil {
			return nil, err
		}
		team := 1
		if text := args["team"]; text != "" {
			if team, err = strconv.Atoi(text); err != nil || team < 0 || team > 1 {
				return nil, fmt.Errorf("team is %q, not 0 or 1", text)
			}
		}
		mm := srv.mm
		if mm == nil {
			return nil, errors.New("the matchmaker is not running")
		}
		ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
		defer cancel()
		info, err := srv.game.PlayerOf(ctx, accounts.ID(with))
		if err != nil {
			return nil, err
		}
		if info == nil {
			return nil, fmt.Errorf("%s is in no match", with)
		}
		srv.lobby.LockState()
		defer srv.lobby.UnlockState()
		if err := mm.JoinPlayer(accounts.ID(name), info.Match, team); err != nil {
			return nil, err
		}
		return fmt.Sprintf("%s joins %s on team %d", name, info.Match.Label(), team), nil
	}, "account", "with", "team")
	a.HandleAudited("bots.remove", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
		defer cancel()
		return srv.game.RemoveBots(ctx, accounts.ID(name))
	}, "account")
	a.HandleAudited("team.set", func(args map[string]string) (any, error) {
		name, err := argName(map[string]string{"name": args["account"]})
		if err != nil {
			return nil, err
		}
		side, ok := gamehost.ParseSide(args["side"])
		if !ok {
			return nil, fmt.Errorf("side is %q, not attack, defend or none", args["side"])
		}
		return srv.setSide(name, side)
	}, "account", "side")
	a.Handle("map", func(args map[string]string) (any, error) {
		want, err := fieldsArg(args["fields"], mapFieldsOfMap)
		if err != nil {
			return nil, err
		}
		if len(want) > 0 {
			srv.lobby.LockState()
			defer srv.lobby.UnlockState()
			return srv.forcedMapReply(""), nil
		}
		return srv.mapChoice(), nil
	})
	a.HandleAudited("map.set", func(args map[string]string) (any, error) {
		mm := srv.lobby.Matchmaker
		if mm == nil {
			return nil, errors.New("the matchmaker is not running")
		}
		// An operator's change takes the lobby's state lock; the matchmaker's methods run under it.
		srv.lobby.LockState()
		defer srv.lobby.UnlockState()
		if _, err := mm.SetMap(args["map"]); err != nil {
			return nil, err // also when the map is set but could not be kept, which the error then says
		}
		want, err := fieldsArg(args["fields"], mapFieldsOfMap)
		if err != nil {
			return nil, err
		}
		reply := srv.forcedMapReply(srv.cannotPlayText())
		switch {
		case len(want) > 0:
			return reply, nil
		case reply.Message != "":
			return fmt.Sprintf("%s (%s)", reply.Map, reply.Message), nil
		}
		return reply.Map, nil
	}, "map")
	a.Handle("games", func(map[string]string) (any, error) { return srv.RegisteredGames(), nil })
	a.HandleAudited("game.add", func(args map[string]string) (any, error) {
		pid, err := strconv.ParseInt(args["pid"], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("pid is %q, not a process id", args["pid"])
		}
		return srv.AddGame(pid, args["account"])
	}, "pid", "account")
	a.HandleAudited("game.remove", func(args map[string]string) (any, error) {
		pid, err := strconv.ParseInt(args["pid"], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("pid is %q, not a process id", args["pid"])
		}
		started, err := strconv.ParseInt(args["started"], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("started is %q, not a number", args["started"])
		}
		if !srv.RemoveGame(pid, started) {
			return nil, fmt.Errorf("no game of process %d that started at %d is registered", pid, started)
		}
		return map[string]bool{"removed": true}, nil
	}, "pid", "started")
	a.Handle("audit.head", func(map[string]string) (any, error) {
		seq, hash := sec.audit.Head()
		return map[string]any{"entries": seq, "head": hash}, nil
	})
	a.Handle("audit.verify", func(map[string]string) (any, error) {
		entries, err := audit.Verify(sec.auditPath)
		return map[string]any{"entries": entries}, err
	})
	a.Describe(append(slices.Clone(actDocs), rewardActDocs...))
}

// mapChoice is the name of the map every queue plays, matchmaker.NoForcedMap when each card plays its own.
func (srv *Server) mapChoice() string {
	if srv.lobby.Matchmaker == nil {
		return matchmaker.NoForcedMap
	}
	srv.lobby.LockState()
	defer srv.lobby.UnlockState()
	return srv.mapChoiceLocked()
}

// mapFieldsOfMap are the names the fields argument of map and map.set takes.
var mapFieldsOfMap = []string{"cannot_play"}

// forcedMapReply is the reply of map and map.set when fields are asked for.
type forcedMapReply struct {
	Map        string               `json:"map"`  // its name, or none
	GUID       string               `json:"guid"` // "" for none
	Forced     bool                 `json:"forced"`
	CannotPlay []matchmaker.CardRef `json:"cannot_play"` // the cards that keep their own maps
	Message    string               `json:"message,omitempty"`
}

// forcedMapReply is the forced map now, with the message. The caller holds the lobby's state lock.
func (srv *Server) forcedMapReply(message string) forcedMapReply {
	reply := forcedMapReply{Map: matchmaker.NoForcedMap, CannotPlay: []matchmaker.CardRef{}, Message: message}
	if srv.mm == nil {
		return reply
	}
	if g := srv.mm.ForcedMap(); g != 0 {
		reply.Map, reply.GUID, reply.Forced = srv.mm.ForcedMapName(), guid.Format(g), true
		reply.CannotPlay = srv.mm.CannotPlay(g)
	}
	return reply
}

// cannotPlayText says how many cards the forced map does not reach, "" when it reaches them all or none is forced. The
// caller holds the lobby's state lock.
func (srv *Server) cannotPlayText() string {
	if srv.mm == nil {
		return ""
	}
	g := srv.mm.ForcedMap()
	if g == 0 {
		return ""
	}
	unfit := len(srv.mm.CannotPlay(g))
	if unfit == 0 {
		return ""
	}
	return fmt.Sprintf("%d of the %d queue cards have no mode for this map and keep their own maps; changes lists them", unfit, len(srv.mm.Cards()))
}

func (srv *Server) mapChoiceLocked() string {
	if name := srv.lobby.Matchmaker.ForcedMapName(); name != "" {
		return name
	}
	return matchmaker.NoForcedMap
}

// verifierArg is the verifier an account act carries: made from the password by the command line on this machine.
func verifierArg(args map[string]string) (srp.Verifier, error) {
	salt, err := hex.DecodeString(args["salt"])
	if err != nil {
		return srp.Verifier{}, errors.New("the salt does not read as hex")
	}
	v, err := hex.DecodeString(args["verifier"])
	if err != nil {
		return srp.Verifier{}, errors.New("the verifier does not read as hex")
	}
	iterations, err := strconv.ParseUint(args["iterations"], 10, 32)
	if err != nil {
		return srp.Verifier{}, errors.New("the iteration count does not read")
	}
	return srp.Verifier{Salt: salt, V: v, Iterations: uint32(iterations)}, nil
}

// setSide keeps the side a player asks for in its profile and moves the player there when its match has such sides. The answer
// says what came of it.
func (srv *Server) setSide(name string, side gamehost.Side) (string, error) {
	err := func() error {
		srv.lobby.LockState()
		defer srv.lobby.UnlockState()
		account, err := srv.lobby.Accounts.Get(name)
		if err != nil {
			return err
		}
		account.Profile.Side = string(side)
		return account.Save()
	}()
	if err != nil {
		return "", err
	}
	if side == gamehost.SideNone {
		return fmt.Sprintf("%s asks for no side now", name), nil
	}
	ctx, cancel := context.WithTimeout(srv.lobby.Context(), 10*time.Second)
	defer cancel()
	choice, err := srv.game.ChooseSide(ctx, accounts.ID(name), side)
	switch {
	case errors.Is(err, gamehost.ErrNotPlaying):
		return fmt.Sprintf("kept: %s is in no match now, its next one uses the side %s", name, side), nil
	case errors.Is(err, gamehost.ErrNoSides):
		return fmt.Sprintf("kept: the match %s plays has no attacking and defending team", name), nil
	case errors.Is(err, gamehost.ErrTeamFull):
		return fmt.Sprintf("kept: the team that has the side %s is full now", side), nil
	case err != nil:
		return "", err
	case choice.Pending:
		return fmt.Sprintf("kept: %s is moved once the mode has named its sides", name), nil
	case !choice.Moved:
		return fmt.Sprintf("%s has the side %s already, in team %d", name, side, choice.Team), nil
	}
	return fmt.Sprintf("%s has the side %s now, in team %d, and respawns there", name, side, choice.Team), nil
}

// parseBotPress reads the bot.press act's arguments: buttons (the command's button bits, hex with 0x or decimal), ticks (1 to
// 3600), bot (last, enemy, ally, all, enemies, allies or an entity id; last when left out) and face (player: aim at the account's hero, the default;
// keep: the bot's own facing; a number: turn to that yaw in degrees and keep it).
func parseBotPress(args map[string]string) (gamehost.BotPress, error) {
	var press gamehost.BotPress
	buttons, err := strconv.ParseUint(strings.TrimSpace(args["buttons"]), 0, 32)
	if err != nil {
		return press, fmt.Errorf("buttons is %q, not the command's button bits (0x01 fire, 0x02 secondary, 0x08 ability 1, 0x10 ability 2, 0x20 ultimate, 0x40 jump, 0x80 crouch, 0x800 melee)", args["buttons"])
	}
	ticks, err := strconv.Atoi(strings.TrimSpace(args["ticks"]))
	if err != nil || ticks < 1 || ticks > 3600 {
		return press, fmt.Errorf("ticks is %q, not 1 to 3600", args["ticks"])
	}
	if press.Which, err = gamehost.ParseBotWhich(args["bot"]); err != nil {
		return press, err
	}
	press.Buttons, press.Ticks = int(buttons), ticks
	if walk := strings.TrimSpace(args["walk"]); walk != "" {
		forward, right, ok := strings.Cut(walk, ",")
		f, ferr := strconv.Atoi(forward)
		r, rerr := strconv.Atoi(right)
		if !ok || ferr != nil || rerr != nil || f < -127 || f > 127 || r < -127 || r > 127 {
			return press, fmt.Errorf("walk is %q, not forward,right from -127 to 127", args["walk"])
		}
		press.Forward, press.Right = f, r
	}
	switch face := strings.ToLower(strings.TrimSpace(args["face"])); face {
	case "", "player":
	case "keep":
		press.Keep = true
	default:
		yaw, err := strconv.ParseFloat(face, 64)
		if err != nil || math.IsNaN(yaw) || math.IsInf(yaw, 0) {
			return press, fmt.Errorf("face is %q, not player, keep or a yaw in degrees", args["face"])
		}
		press.Keep, press.Yaw = true, &yaw
	}
	return press, nil
}

// parseFaceAim reads a facing test command's aim: at X,Y,Z (the at argument, or the word "at" as the yaw with the point as
// the pitch, as the CLI's face ACCOUNT at X,Y,Z sends it), else a yaw in degrees and a pitch in degrees (0 when left out).
func parseFaceAim(args map[string]string) (gamehost.FaceAim, error) {
	yawText, pitchText, atText := strings.TrimSpace(args["yaw"]), strings.TrimSpace(args["pitch"]), strings.TrimSpace(args["at"])
	if strings.EqualFold(yawText, "at") {
		yawText, pitchText, atText = "", "", pitchText
	}
	if atText != "" {
		if yawText != "" || pitchText != "" {
			return gamehost.FaceAim{}, fmt.Errorf("face takes a yaw and pitch or a point, not both")
		}
		at, err := parseAt(atText)
		if err != nil {
			return gamehost.FaceAim{}, err
		}
		return gamehost.FaceAim{At: &at}, nil
	}
	number := func(what, text string) (float64, error) {
		v, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, fmt.Errorf("%s is %q, not degrees", what, text)
		}
		return v, nil
	}
	var aim gamehost.FaceAim
	var err error
	if aim.Yaw, err = number("yaw", yawText); err != nil {
		return aim, err
	}
	if pitchText != "" {
		if aim.Pitch, err = number("pitch", pitchText); err != nil {
			return aim, err
		}
	}
	return aim, nil
}

// parseAt reads a place of the map, X,Y,Z in metres (teleport, bot.teleport).
func parseAt(text string) ([3]float64, error) {
	var at [3]float64
	parts := strings.Split(text, ",")
	if len(parts) != 3 {
		return at, fmt.Errorf("at is %q, not X,Y,Z", text)
	}
	for i, part := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return at, fmt.Errorf("at is %q, not X,Y,Z", text)
		}
		at[i] = v
	}
	return at, nil
}

// parseBotOptions reads the bot act's mode words and place (docs/ADMIN-PROTOCOL.md, bot).
func parseBotOptions(args map[string]string) (gamehost.BotOptions, error) {
	var option gamehost.BotOptions
	if mode := strings.TrimSpace(args["mode"]); mode != "" {
		for _, word := range strings.Split(mode, ",") {
			switch strings.TrimSpace(word) {
			case "enemy": // the default team, a word for a row that names a place and no other mode
			case "passive":
				option.Passive = true
			case "ally":
				option.Team = gamehost.BotSelf
			case "follow":
				option.Follow = true
			default:
				return option, fmt.Errorf("mode is %q, not a list of enemy, passive, ally and follow (ally,follow)", mode)
			}
		}
	}
	if place := strings.TrimSpace(args["place"]); place != "" {
		var nums []float64
		for _, part := range strings.Split(place, ",") {
			v, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return option, fmt.Errorf("place is %q, not X,Y,Z or AHEAD[,RIGHT]", place)
			}
			nums = append(nums, v)
		}
		switch len(nums) {
		case 3:
			option.Place = &gamehost.BotPlace{At: &[3]float64{nums[0], nums[1], nums[2]}}
		case 1, 2:
			option.Place = &gamehost.BotPlace{Ahead: nums[0]}
			if len(nums) == 2 {
				option.Place.Right = nums[1]
			}
		default:
			return option, fmt.Errorf("place is %q, not X,Y,Z or AHEAD[,RIGHT]", place)
		}
	}
	return option, nil
}

// redactSwitchAudit replaces secret switch values (such as OW174_SIGNUP_CODE) with a non-secret marker before the
// args reach the audit log or openwatch.log, so invite codes never leak to logs and strong hex codes are not
// rejected by the audit secret filter.
func redactSwitchAudit(args map[string]string) map[string]string {
	if !strings.EqualFold(strings.TrimSpace(args["name"]), SignUpSwitch) {
		return args
	}
	out := make(map[string]string, len(args))
	for k, v := range args {
		out[k] = v
	}
	if strings.TrimSpace(out["value"]) == "" {
		out["value"] = "<cleared>"
	} else {
		out["value"] = "<set>"
	}
	return out
}
