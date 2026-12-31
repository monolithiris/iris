// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package voiceserver

// Vivox access tokens as the lobby signs them (internal/voice Signer.Token):
// base64url("{}") "." base64url(claims) "." base64url(HMAC-SHA256(key, first two parts)). Login tokens carry
// {"iss","exp","vxa":"login","vxi","f"}; join tokens add "t", the channel URI, with vxa "join" (Vivox also has
// "join_muted"). f is the user URI "sip:.<issuer>.<user>.@<domain>", t the channel URI
// "sip:confctl-g-<issuer>.<channel>@<domain>"; the node of each (between "sip:" and "@") is what a login and a MUC
// room are bound to (xmpp.go).

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

type claims struct {
	Issuer  string `json:"iss"`
	Expires int64  `json:"exp"`
	Action  string `json:"vxa"`
	Serial  uint64 `json:"vxi"`
	From    string `json:"f"`
	To      string `json:"t,omitempty"`
	Host    string `json:"h,omitempty"` // a login's: the host the player dialed (Config.Dialed)
}

// tokenSkew is how far past exp a token is still taken (clock drift between the lobby and this host).
const tokenSkew = 30 * time.Second

var errNoKey = errors.New("no signing key")

// checkToken verifies a token's signature and expiry with key and returns its claims. A token that fails
// still returns what could be decoded, so the log can show why.
func checkToken(token string, key []byte, issuer string, now time.Time) (claims, error) {
	var c claims
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return c, errors.New("not three parts")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return c, fmt.Errorf("payload: %w", err)
	}
	if err := json.Unmarshal(payload, &c); err != nil {
		return c, fmt.Errorf("claims: %w", err)
	}
	if len(key) == 0 {
		return c, errNoKey
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(parts[0] + "." + parts[1]))
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(sig, mac.Sum(nil)) {
		return c, errors.New("bad signature")
	}
	if issuer != "" && c.Issuer != issuer {
		return c, fmt.Errorf("issuer %q", c.Issuer)
	}
	if now.After(time.Unix(c.Expires, 0).Add(tokenSkew)) {
		return c, fmt.Errorf("expired %s ago", now.Sub(time.Unix(c.Expires, 0)).Round(time.Second))
	}
	return c, nil
}

// sipNode is the node of a sip URI "sip:<node>@<domain>" (the user of f, the channel of t); ok is false for any
// other shape.
func sipNode(uri string) (string, bool) {
	rest, ok := strings.CutPrefix(uri, "sip:")
	if !ok {
		return "", false
	}
	node, domain, ok := strings.Cut(rest, "@")
	if !ok || node == "" || domain == "" {
		return "", false
	}
	return node, true
}

// The replay set's caps on live tokens (a token lives until its exp + tokenSkew, about 2 minutes): one account takes
// few in that time (a login and a join per channel, the lobby answers at most 10 of each a minute), one address the
// calls it may hold times as many; the cap of the whole set is a backstop only, sized from the calls the server holds.
// A principal at its cap is refused, and only that principal: the others' tokens are still taken.
const (
	replayPerUser  = 16
	replayPerCall  = 4    // live tokens per call an address or the server may hold
	replayMinTotal = 1024 // the cap of the whole set at least
)

// replaySweepEvery is how often expired entries are dropped (also whenever a cap is reached).
const replaySweepEvery = 30 * time.Second

// replaySet takes each token once, by its vxi, as Vivox does ("Access Token Already Used"): a vxi is kept until its
// token's exp + tokenSkew, after which checkToken refuses the token anyway. The lobby numbers login and join tokens
// from one counter that starts at its start time in milliseconds (internal/voice NewSigner), so a vxi is unique
// across both kinds and lobby restarts.
type replaySet struct {
	mu             sync.Mutex
	perUser, perIP int // live tokens of one account (the token's user), of one remote address
	max            int // live tokens in all
	until          map[uint64]replayEntry
	ofUser         map[string]int
	ofIP           map[string]int
	lastSweep      time.Time
}

type replayEntry struct {
	until    time.Time
	user, ip string
}

var errReplayFull = errors.New("too many live tokens (replay set full)")

// newReplaySet caps the live tokens at perUser for one account, perIP for one address and max in all.
func newReplaySet(perUser, perIP, max int) *replaySet {
	return &replaySet{perUser: perUser, perIP: perIP, max: max, until: map[uint64]replayEntry{}, ofUser: map[string]int{},
		ofIP: map[string]int{}}
}

// use takes c's vxi at now, for user (the node the token names) from ip: an error when a token with that vxi was taken
// and is still live, or when user, ip or the set holds as many live tokens as its cap.
func (r *replaySet) use(c claims, user, ip string, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	full := len(r.until) >= r.max || r.ofUser[user] >= r.perUser || r.ofIP[ip] >= r.perIP
	if now.Sub(r.lastSweep) >= replaySweepEvery || full {
		r.sweep(now)
	}
	if e, ok := r.until[c.Serial]; ok && !now.After(e.until) {
		return fmt.Errorf("vxi %d already used", c.Serial)
	}
	switch {
	case r.ofUser[user] >= r.perUser:
		return fmt.Errorf("%d live tokens of this account already", r.ofUser[user])
	case r.ofIP[ip] >= r.perIP:
		return fmt.Errorf("%d live tokens of this address already", r.ofIP[ip])
	case len(r.until) >= r.max:
		return errReplayFull
	}
	r.drop(c.Serial)
	r.until[c.Serial] = replayEntry{until: time.Unix(c.Expires, 0).Add(tokenSkew), user: user, ip: ip}
	r.ofUser[user]++
	r.ofIP[ip]++
	return nil
}

func (r *replaySet) sweep(now time.Time) {
	for vxi, e := range r.until {
		if now.After(e.until) {
			r.drop(vxi)
		}
	}
	r.lastSweep = now
}

// drop forgets vxi and counts it out of its principals.
func (r *replaySet) drop(vxi uint64) {
	e, ok := r.until[vxi]
	if !ok {
		return
	}
	delete(r.until, vxi)
	if r.ofUser[e.user]--; r.ofUser[e.user] <= 0 {
		delete(r.ofUser, e.user)
	}
	if r.ofIP[e.ip]--; r.ofIP[e.ip] <= 0 {
		delete(r.ofIP, e.ip)
	}
}
