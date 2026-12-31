// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package fakeclient

import (
	"encoding/json"
	"fmt"
	"io"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
)

// Options say what Run does.
type Options struct {
	Addr   string // lobby host:port
	SignIn SignIn // what the Battle.net sign-in gave the client
	// Log is an optional independently captured client log: its announcement and login are replayed, the login
	// with the sign-in's session key.
	Log string
	// Schemas are the client's message schemas.
	Schemas *jamcodec.Schemas
	// LoginWait and ReplyWait are how long each phase listens (defaults 4 s and 3 s).
	LoginWait, ReplyWait time.Duration
}

// Summary counts what decoded and what did not.
type Summary struct {
	LoginOK, LoginBad, ReplyOK, ReplyBad int
	// Account is the account id the server's hello (20500) named; 0 when none came.
	Account uint64
	// LoggedIn is true when the login's answer held the hello, the player card and the preload lists.
	LoggedIn bool
}

// Bad is true when any message failed to decode.
func (s Summary) Bad() bool { return s.LoginBad+s.ReplyBad > 0 }

func show(out io.Writer, results []Result) (ok, bad int) {
	for _, r := range results {
		if r.Err != nil {
			bad++
			fmt.Fprintf(out, "  BAD %08X/%d %6dB  %v\n", r.CRC, r.ID, r.Size, r.Err)
			continue
		}
		ok++
		shown, _ := json.Marshal(r.Value)
		if len(shown) > 110 {
			shown = shown[:110]
		}
		fmt.Fprintf(out, "  OK  %08X/%d %6dB  %s\n", r.CRC, r.ID, r.Size, shown)
	}
	return ok, bad
}

// Run plays a login and a few requests against a lobby and decodes every reply.
func Run(o Options, out io.Writer) (Summary, error) {
	if o.LoginWait == 0 {
		o.LoginWait = 4 * time.Second
	}
	if o.ReplyWait == 0 {
		o.ReplyWait = 3 * time.Second
	}
	groups, login, err := loginMessage(o)
	if err != nil {
		return Summary{}, err
	}
	c, err := Dial(o.Addr, o.Schemas, o.SignIn)
	if err != nil {
		return Summary{}, err
	}
	defer c.Close()
	if err := c.Announce(groups); err != nil {
		return Summary{}, err
	}
	if err := c.Send(jamgroups.OutConnect, 21800, login); err != nil {
		return Summary{}, err
	}
	var s Summary
	fmt.Fprintln(out, "login:")
	answer := c.Drain(o.LoginWait)
	s.LoginOK, s.LoginBad = show(out, answer)
	fmt.Fprintf(out, "login frames: %d ok, %d bad\n\n", s.LoginOK, s.LoginBad)
	seen := map[uint32]bool{}
	for _, r := range answer {
		if r.Err != nil || r.CRC != jamgroups.InConnect {
			continue
		}
		seen[r.ID] = true
		if r.ID == 20500 {
			s.Account = jamcodec.UintAt(jamcodec.MessageAt(r.Value, "+0x78"), "+0x0")
		}
	}
	s.LoggedIn = seen[20500] && seen[20502] && seen[20505]

	fmt.Fprintln(out, "open box / name query / store / equip / purchase / profile:")
	for _, r := range probeRequests(s.Account) {
		if err := c.Send(r.crc, r.id, r.value); err != nil {
			return s, fmt.Errorf("sending %08X/%d: %w", r.crc, r.id, err)
		}
	}
	s.ReplyOK, s.ReplyBad = show(out, c.Drain(o.ReplyWait))
	fmt.Fprintf(out, "reply frames: %d ok, %d bad\n", s.ReplyOK, s.ReplyBad)
	return s, nil
}

// loginMessage is the groups to announce and the login to send: the ones captured in the log, else an empty
// login; either carries the sign-in's session key.
func loginMessage(o Options) (groups []uint32, login jamcodec.Message, err error) {
	groups = o.Schemas.Groups()
	if o.Log != "" {
		announce, err := Captured(o.Log, 0, 0)
		if err != nil {
			return nil, nil, err
		}
		if groups, err = parseAnnounce(announce); err != nil {
			return nil, nil, err
		}
		body, err := Captured(o.Log, 25, 0)
		if err != nil {
			return nil, nil, err
		}
		if login, err = o.Schemas.Decode(jamgroups.OutConnect, 21800, body, false); err != nil {
			return nil, nil, err
		}
	} else if login, err = o.Schemas.Empty(jamgroups.OutConnect, 21800); err != nil {
		return nil, nil, err
	}
	if err := withSessionKey(login, o.SignIn.SessionKey); err != nil {
		return nil, nil, err
	}
	return groups, login, nil
}

type request struct {
	crc   uint32
	id    uint32
	value jamcodec.Message
}

// probeRequests are the requests sent after the login, about the player's own account: open a box, a name query,
// the store, an equip, a purchase and a career profile.
func probeRequests(account uint64) []request {
	player := jamcodec.Message{"+0x0": account, "+0x8": uint64(1) << 56}
	// hero is any hero of the roster (the request only needs a hero GUID).
	hero, skin, icon := uint64(guidname.TypeHero)|0x29, uint64(guidname.UnlockSkinIllidan), uint64(guidname.UnlockIconTop500)
	return []request{
		{jamgroups.ProgressionOut, 24201, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{uint64(1), uint64(0)}}}},
		{jamgroups.NameQuery, 58202, jamcodec.Message{"+0x78": []any{player}}},
		{jamgroups.StoreQuery, 26500, jamcodec.Message{"+0x7C": uint64(5), "+0x80": uint64(1), "+0x88": "RU"}},
		{jamgroups.GalleryOut, 24500, jamcodec.Message{"+0x78": hero, "+0x80": skin, "+0x88": uint64(0)}},
		{jamgroups.GalleryOut, 24500, jamcodec.Message{"+0x78": uint64(0), "+0x80": icon, "+0x88": uint64(0)}},
		{jamgroups.ProgressionOut, 24203, jamcodec.Message{"+0x78": skin}},
		{jamgroups.SocialOut, 22206, jamcodec.Message{"+0x78": player, "+0x88": player, "+0x98": uint64(1)}},
	}
}
