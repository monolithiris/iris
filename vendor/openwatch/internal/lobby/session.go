// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamframe"
	"openwatch/internal/jamgroups"
	"openwatch/internal/jamhandshake"
	"openwatch/internal/sendpace"
	"openwatch/internal/services"
	"openwatch/internal/tasks"
	"openwatch/internal/telemetry"
)

// Message ids and timings the session itself knows.
const (
	// LoginMessage is the only message accepted before the player is logged in.
	LoginMessage = 21800
	// PlayerCard (20816) {+0x78 record} fills the client's player cache and adds a Nearby Players entry, which
	// NearbyPlayerGone (20817) {+0x78 account id} takes away.
	PlayerCard, NearbyPlayerGone = 20816, 20817
	// FriendCards (20809) replaces the client's list of friends' cards.
	FriendCards      = 20809
	disconnectClient = 20503
	kickGrace        = 1500 * time.Millisecond
	pollInterval     = 2 * time.Second  // how often the read loop wakes up to send a keep-alive
	keepAliveEvery   = 10 * time.Second // keep-alive after this much quiet
)

// WithoutPartyState drops the party state message, because Session.PartyMessages builds a fresher one.
func WithoutPartyState(messages []content.Msg) []content.Msg {
	kept := make([]content.Msg, 0, len(messages))
	for _, m := range messages {
		if m.CRC != jamgroups.Party || m.ID != 20700 {
			kept = append(kept, m)
		}
	}
	return kept
}

// Session is one connected client: reading and sending messages, and the logged-in player.
type Session struct {
	Server *Server
	ConnID int
	// Local is true when the game runs on this PC.
	Local bool
	// Seq is the connection's sequence number from the handshake.
	Seq uint32

	conn    net.Conn
	channel *jamhandshake.Channel
	// registered is the account registered for the connection's game, when hasRegistered.
	registered    string
	hasRegistered bool

	mu       sync.RWMutex // guards account and ident
	account  *accounts.Account
	ident    content.Identity
	loggedIn atomic.Bool

	// PartyChannel is the party chat channel the client has joined; WatchedGroups are the party ids it picked in
	// the group finder (52204). Both belong to the server's state lock.
	PartyChannel      content.Message
	WatchedGroups     map[[2]uint64]bool
	friendGames       map[uint64]content.Message // entries sent to this client, under the server's state lock
	presenceMatch     gamehost.MatchID
	matchActivity     content.PresenceActivity
	presenceSpectator bool
	announcedActivity content.PresenceActivity

	// annMu guards crcAt and wireOf, which the announcement sets; sending and receiving read them.
	annMu  sync.RWMutex
	crcAt  map[int]uint32 // wire index to protocol group CRC, from the announcement
	wireOf map[uint32]int // protocol group CRC to wire index

	// sendMu makes a frame's encryption and its place in out one step, so the frames leave in the order the cipher
	// made them. out is what the writer, which Run starts, writes to conn.
	sendMu sync.Mutex
	out    *outbox
	closed atomic.Bool

	player *matchPlayer // the session as the matchmaker sees it
	// gameHost and reachHost are the last hosts the sign-in named for the player (GameHost, ReachHost).
	gameHost, reachHost keptHost

	// ReplaysSent are the replays this connection's client was given a row of (handlers' replays.go). It belongs to the
	// server's state lock.
	ReplaysSent map[[2]uint64]bool
	// ReplayPinsSent tracks saved entries that need an explicit removal on expiry.
	ReplayPinsSent map[[2]uint64]bool
	// Imports counts the session's Import Code requests (handlers' customcode.go), so that a code fetched for an earlier
	// one is not applied over a newer one. ImportInFlight caps each session to one outbound retail code fetch at a time.
	// Both belong to the server's state lock.
	Imports        uint64
	ImportInFlight bool

	// fanOut is when the session's last requests of handlers that send to other players' sessions were taken, at most
	// Settings.FanOutBurst of them, and fanOutDropped how many were dropped past that bound. Only the read loop touches them.
	fanOut        []time.Time
	fanOutDropped uint64
	// reqTokens is the session's request bucket (Settings.RequestRate), filled to RequestBurst at reqAt; reqDropped counts the
	// requests refused for want of a token. chat is when the last chat lines were taken. Only the read loop touches them,
	// except chat, which a handler touches under the state lock; the two never overlap in a session (one frame at a time).
	reqTokens  float64
	reqAt      time.Time
	reqDropped int
	// announces counts Announce control frames received on this connection (capped at maxAnnouncesPerConn).
	announces int
	// integrityTokens rate-limits expensive 38201 integrity blob decoding per session.
	integrityTokens float64
	integrityAt     time.Time
	// bulkTokens is the bucket of the bulk messages (Router.AddBulk), filled to BulkBurst at bulkAt.
	bulkTokens  float64
	bulkAt      time.Time
	bulkDropped int

	// customLaunchDropped tracks gaps in a multipart settings upload.
	customLaunchDropped uint64
	// rulePartsDropped counts the Workshop editor's rule parts missed since TakeRulePartsDropped.
	rulePartsDropped int
	chat             []time.Time
	// voiceAsks is when the last voice credentials requests of each kind were answered (TakeVoiceAsk), voiceToldAt when a
	// refused one was last logged. Only the read loop touches them.
	voiceAsks   [VoiceAskKinds][]time.Time
	voiceToldAt [VoiceAskKinds]time.Time

	// ctx ends when the connection does; stop ends it. tasks counts the goroutines started with Go, which Run
	// waits for; once holds the names GoOnce has started.
	ctx   context.Context
	stop  context.CancelFunc
	tasks sync.WaitGroup
	once  sync.Map

	integrity integrityState
}

var _ services.Session = (*Session)(nil)

// NewSession makes the session of a connection whose handshake is done.
func NewSession(server *Server, conn net.Conn, channel *jamhandshake.Channel, connID int) *Session {
	s := &Session{
		Server: server, ConnID: connID, conn: conn, channel: channel, Seq: channel.Seq, out: newOutbox(),
		WatchedGroups: map[[2]uint64]bool{}, crcAt: map[int]uint32{}, wireOf: map[uint32]int{},
	}
	s.player = &matchPlayer{s}
	s.ctx, s.stop = context.WithCancel(server.Context())
	if addr, err := netip.ParseAddrPort(conn.RemoteAddr().String()); err == nil {
		s.Local = addr.Addr().IsLoopback()
	}
	return s
}

// RegisteredAccount is the account its launcher registered the connection's game to play; false when none did.
func (s *Session) RegisteredAccount() (string, bool) { return s.registered, s.hasRegistered }

// Address is the client's address.
func (s *Session) Address() netip.Addr { return remoteAddr(s.conn) }

// SignIn is the connection id the client's handshake named: the sign-in the connection belongs to.
func (s *Session) SignIn() uint64 { return s.channel.CID }

// Patched reports whether the player's game has the install add-on's change, as its sign-in recorded.
func (s *Session) Patched() bool {
	return s.Server.SignIns != nil && s.Server.SignIns.Patched(s.SignIn())
}

// Account is the logged-in account, or nil.
func (s *Session) Account() *accounts.Account {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.account
}

// Ident is the player's ids on this connection.
func (s *Session) Ident() content.Identity {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ident
}

// Bind ties an account and its ids to the session.
func (s *Session) Bind(account *accounts.Account, ident content.Identity) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.account, s.ident = account, ident
}

// Profile is the logged-in player's profile.
func (s *Session) Profile() *accounts.Profile { return s.Account().Profile }

// LoggedIn reports whether the player logged in.
func (s *Session) LoggedIn() bool { return s.loggedIn.Load() }

// SetLoggedIn marks the login as done (or over).
func (s *Session) SetLoggedIn(v bool) {
	s.loggedIn.Store(v)
	if v {
		s.GameHost()
		s.ReachHost()
	}
}

// keptHost is the last host a lookup named. A player's sign-in can end while the player is online (signon.Server ends old ones);
// without its host the game would be told the server's own address, which behind a tunnel no player reaches (#740).
type keptHost struct{ last atomic.Pointer[string] }

func (k *keptHost) look(account *accounts.Account, lookup func(account string) string) string {
	if account != nil && lookup != nil {
		if host := lookup(account.Name); host != "" {
			k.last.Store(&host)
		}
	}
	if last := k.last.Load(); last != nil {
		return *last
	}
	return ""
}

// GameHost is Server.GameHost of the session's account, or the last one it named; "" for none.
func (s *Session) GameHost() string { return s.gameHost.look(s.Account(), s.Server.GameHost) }

// ReachHost is Server.ReachHost of the session's account, or the last one it named; "" for none.
func (s *Session) ReachHost() string { return s.reachHost.look(s.Account(), s.Server.ReachHost) }

// SetIntegrityConsent records verified player consent and optional own-DLL SHA-256 on the session.
func (s *Session) SetIntegrityConsent(digest, ownDLLSHA256 string) {
	ownHash := strings.ToLower(strings.TrimSpace(ownDLLSHA256))
	verified := false
	if s.Server != nil && ownHash != "" {
		verified = VerifyOwnDLLHash(s.Server.KnownModules, ownHash)
	}
	s.integrity.mu.Lock()
	s.integrity.consentDigest = digest
	s.integrity.ownDLLSHA256 = ownHash
	s.integrity.ownDLLVerified = verified
	s.integrity.mu.Unlock()
}

// IntegrityConsented reports whether this session holds verified integrity consent for the active server policy.
func (s *Session) IntegrityConsented() bool {
	s.integrity.mu.Lock()
	defer s.integrity.mu.Unlock()
	return s.integrity.consentDigest != ""
}

// IntegritySnapshot returns a point-in-time snapshot of this session's integrity state for the admin API.
func (s *Session) IntegritySnapshot() IntegritySnapshot {
	var account string
	if a := s.Account(); a != nil {
		account = a.Name
	}
	s.integrity.mu.Lock()
	defer s.integrity.mu.Unlock()
	return IntegritySnapshot{
		Account:         account,
		ConnID:          s.ConnID,
		ConsentDigest:   s.integrity.consentDigest,
		Consented:       s.integrity.consentDigest != "",
		OwnDLLSHA256:    s.integrity.ownDLLSHA256,
		OwnDLLVerified:  s.integrity.ownDLLVerified,
		ProbesSent:      s.integrity.probesSent,
		Detections:      s.integrity.detections,
		LastDetection:   s.integrity.lastDetection,
		LastDetectionAt: s.integrity.lastDetectionAt,
	}
}

func (s *Session) markIntegrityEnforced() bool {
	s.integrity.mu.Lock()
	defer s.integrity.mu.Unlock()
	if s.integrity.enforced {
		return false
	}
	s.integrity.enforced = true
	return true
}

// RecordIntegrityDetection increments this session's detection count and remembers the latest detection reason.
func (s *Session) RecordIntegrityDetection(reason string) int {
	now := time.Now()
	if s.Server != nil {
		now = s.Server.Now()
	}
	s.integrity.mu.Lock()
	s.integrity.detections++
	s.integrity.lastDetection = reason
	s.integrity.lastDetectionAt = now
	n := s.integrity.detections
	s.integrity.mu.Unlock()
	return n
}

// RecordIntegrityAlert records a server-side integrity finding (such as an unverified launcher DLL)
// to both the session snapshot and Server.Integrity.
func (s *Session) RecordIntegrityAlert(name, kind, reason string, extra jamcodec.Message) {
	s.RecordIntegrityDetection(reason)
	if s.Server == nil {
		return
	}
	now := s.Server.Now()
	var account string
	if a := s.Account(); a != nil {
		account = a.Name
	}
	val := jamcodec.Message{
		"kind":            kind,
		"detection":       true,
		"detectionReason": reason,
	}
	for k, v := range extra {
		val[k] = v
	}
	if s.Server.takeIntegrityLine(account, true, now) {
		s.Server.Integrity.Add(telemetry.Report{
			Time:      now,
			Source:    "lobby",
			Account:   account,
			Name:      name,
			Value:     val,
			Detection: true,
		})
	}
}

// RecordIntegrityScan tracks an outgoing 38300 scanner probe round.
func (s *Session) RecordIntegrityScan() {
	s.integrity.mu.Lock()
	s.integrity.probesSent++
	s.integrity.mu.Unlock()
}

func (s *Session) handleIntegrityReport(account string, msgID uint32, value jamcodec.Message) {
	srv := s.Server
	now := srv.Now()
	if !s.takeIntegrity(now) {
		return
	}
	if msgID == 38201 && !srv.hasIntegrityBudget(account, now) {
		return
	}
	name, named := s.decodeTelemetryReport(msgID, value)
	reason, detected := integrityDetectionReason(msgID, named, srv.Settings)
	if detected {
		s.RecordIntegrityDetection(reason)
		if m, ok := named.(jamcodec.Message); ok {
			m["detection"] = true
			m["detectionReason"] = reason
		}
	}
	report := telemetry.Report{Time: now, Source: "lobby", Account: account, Name: name, ID: msgID, Value: named, Detection: detected}
	if srv.takeIntegrityLine(account, detected, now) {
		srv.Integrity.Add(report)
	}
	if detected && srv.Settings.IntegrityMode == IntegrityEnforce {
		srv.EnforceIntegrity(s, reason)
	}
}

// Logf writes a line to the log with the session's prefix.
func (s *Session) Logf(format string, args ...any) { s.Server.log().Infof(s.prefix()+format, args...) }

// Warnf writes a warning.
func (s *Session) Warnf(format string, args ...any) { s.Server.log().Warnf(s.prefix()+format, args...) }

func (s *Session) prefix() string {
	who := ""
	if a := s.Account(); a != nil {
		who = " " + a.Name
	}
	return fmt.Sprintf("[lobby #%d%s] ", s.ConnID, who)
}

// Save writes the player's profile.
func (s *Session) Save() {
	if err := s.Account().Save(); err != nil {
		s.Warnf("[!] Could not save the profile: %v", err)
	}
}

// SaveLater is Save for a handler: the profile's content is taken now, and written once the handler has returned and the
// state lock is let go (run), so that no other player waits for the disk. A save of the account before then writes it
// first (accounts.Account.SaveLater).
func (s *Session) SaveLater() {
	failed := func(err error) { s.Warnf("[!] Could not save the profile: %v", err) }
	if err := s.Account().SaveLater(failed); err != nil {
		failed(err)
	}
}

// Disconnect closes the connection and drops the frames still queued for it. The read loop then ends and cleans up.
func (s *Session) Disconnect() {
	s.closed.Store(true)
	s.out.end()
	s.stop()
	s.conn.Close()
}

// Context is the session's lifetime context; it is canceled when the session disconnects.
func (s *Session) Context() context.Context {
	if s.ctx != nil {
		return s.ctx
	}
	return context.Background()
}

// Kick drops the client with a reason: 20503 {reason, close the game} makes the login screen show the reason (a
// 07C text) instead of "lost connection". The client only does that while it is still logged in, so the link
// closes a moment later, once the reason has gone out: the frames queued after it are not waited for.
func (s *Session) Kick(reason uint64) {
	place, _ := s.send(jamgroups.InConnect, disconnectClient, content.Message{"+0x78": reason, "+0x80": false})
	time.AfterFunc(kickGrace, func() {
		tasks.Contain(s, "the kick", func() {
			s.out.drainTo(place, writeTimeout)
			s.Disconnect()
		})
	})
}

const (
	maxAnnounceGroups   = 255
	maxAnnouncesPerConn = 4
	maxLoggedMissingCRC = 8
	integrityBurst      = 64.0
	integrityRate       = 10.0
)

// Announce remembers the protocol groups the client announced. Their order gives the wire index.
func (s *Session) Announce(crcs []uint32) {
	if len(crcs) > maxAnnounceGroups {
		crcs = crcs[:maxAnnounceGroups]
	}
	crcAt := make(map[int]uint32, len(crcs))
	wireOf := make(map[uint32]int, len(crcs))
	var missing []string
	extraMissing := 0
	for i, crc := range crcs {
		crcAt[i+1] = crc
		wireOf[crc] = i + 1
		if _, err := s.Server.Schemas.Base(crc); err != nil {
			if len(missing) < maxLoggedMissingCRC {
				missing = append(missing, fmt.Sprintf("%08X", crc))
			} else {
				extraMissing++
			}
		}
	}
	s.annMu.Lock()
	s.crcAt, s.wireOf = crcAt, wireOf
	s.annMu.Unlock()
	msg := fmt.Sprintf("[+] Client announced %d protocol groups", len(crcs))
	if len(missing) > 0 {
		if extraMissing > 0 {
			msg += fmt.Sprintf(" (no schema: %v +%d more)", missing, extraMissing)
		} else {
			msg += fmt.Sprintf(" (no schema: %v)", missing)
		}
	}
	s.Logf("%s", msg)
}

func (s *Session) wire(crc uint32) (int, bool) {
	s.annMu.RLock()
	defer s.annMu.RUnlock()
	w, ok := s.wireOf[crc]
	return w, ok
}

// Send encodes a message and queues it for the client; the writer sends it. It returns false when nothing was queued:
// the client did not announce the group, the value does not fit the schema (a bug, logged) or the connection is closed.
func (s *Session) Send(crc, msgID uint32, value content.Message) bool {
	_, ok := s.send(crc, msgID, value)
	return ok
}

// send is Send, and also gives the message's place in the queue (outbox.push).
func (s *Session) send(crc, msgID uint32, value content.Message) (uint64, bool) {
	if s.closed.Load() {
		return 0, false
	}
	payload, ok := s.payload(crc, msgID, value)
	if !ok {
		return 0, false
	}
	place, err := s.queue(payload)
	if err != nil {
		if !errors.Is(err, net.ErrClosed) {
			s.Warnf("[!] Could not send %08X/%d: %v", crc, msgID, err)
		}
		return 0, false
	}
	return place, true
}

// payload encodes a message as it goes in its frame; false (logged) when the client did not announce the group or the
// value does not fit the schema.
func (s *Session) payload(crc, msgID uint32, value content.Message) ([]byte, bool) {
	wire, ok := s.wire(crc)
	if !ok || wire < 1 || wire > 255 {
		s.Warnf("[!] Skipped %d: protocol %08X not announced", msgID, crc)
		return nil, false
	}
	schemas := s.Server.Schemas
	header, err := schemas.Header(crc, byte(wire), msgID)
	var body []byte
	if err == nil {
		body, err = schemas.Encode(crc, msgID, value)
	}
	if err != nil {
		s.Warnf("[!] Could not build %08X/%d: %v", crc, msgID, err)
		return nil, false
	}
	return append(header, body...), true
}

// SendRun encodes the bodies once and sends a complete run to each client with room for it.
// It returns the number of clients that went without the run.
func (s *Server) SendRun(players []*Session, crc, msgID uint32, values []content.Message) (without int) {
	if len(values) == 0 {
		return 0
	}
	var bodies [][]byte
	var size int
	for _, player := range players {
		if player.closed.Load() || !player.out.roomFor(len(values), 0) {
			without++
			continue
		}
		wire, ok := player.wire(crc)
		if !ok || wire < 1 || wire > 255 {
			player.Warnf("[!] Skipped %d: protocol %08X not announced", msgID, crc)
			without++
			continue
		}
		header, err := s.Schemas.Header(crc, byte(wire), msgID)
		if err != nil {
			s.log().Warnf("[!] Could not build %08X/%d: %v", crc, msgID, err)
			return len(players)
		}
		if bodies == nil {
			bodies, size, err = s.runBodies(crc, msgID, len(header), values)
			if err != nil {
				if !errors.Is(err, errBackedUp) {
					s.log().Warnf("[!] Could not build %08X/%d: %v", crc, msgID, err)
				}
				return len(players)
			}
		}
		if !player.sendRun(header, bodies, size) {
			without++
		}
	}
	return without
}

func (s *Server) runBodies(crc, msgID uint32, headerSize int, values []content.Message) ([][]byte, int, error) {
	bodies, size := make([][]byte, len(values)), 0
	for i, value := range values {
		body, err := s.Schemas.Encode(crc, msgID, value)
		if err != nil {
			return nil, 0, err
		}
		payloadSize := headerSize + len(body)
		if payloadSize > jamframe.MaxPayload {
			return nil, 0, jamframe.ErrTooLarge
		}
		size += jamframe.FrameSize(payloadSize)
		if size > maxQueuedBytes-runReserveBytes {
			return nil, 0, errBackedUp
		}
		bodies[i] = body
	}
	return bodies, size, nil
}

func (s *Session) sendRun(header []byte, bodies [][]byte, size int) bool {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if s.closed.Load() || !s.out.roomFor(len(bodies), size) {
		return false
	}
	frames := make([][]byte, len(bodies))
	payload := header
	for i, body := range bodies {
		payload = append(payload[:len(header)], body...)
		frame, err := jamframe.Encode(s.channel.Tx, payload)
		if err != nil {
			s.Disconnect()
			return false
		}
		frames[i] = frame
	}
	return s.out.pushRun(frames) == nil
}

// writeTimeout is how long one write to a client may block. Handlers send to other players' sessions while holding the
// state lock, so they only queue; the session's writer waits on the socket, and drops a client that does not read.
var writeTimeout = 5 * time.Second

// A session writes writeBurst bytes at once, and writeRate more every second; what is past that waits for its turn at
// largeSends, the rate all sessions share. So a player's own requests go at once, and a room's settings and Workshop rules,
// which go to every member at each change, do not fill the connection the game datagrams leave by (#647). The burst is one
// slice: a room of twelve makes twelve of them in the same moment.
const (
	writeBurst = sendpace.Slice
	writeRate  = 64 << 10
)

var largeSends = sendpace.New(3 << 20)

// SendRaw frames and encrypts one payload and queues it for the writer; it never waits for the client. It fails with
// net.ErrClosed when the connection is closed, and also when the client has too much waiting for it: the session is
// dropped, with one warning.
func (s *Session) SendRaw(payload []byte) error {
	_, err := s.queue(payload)
	return err
}

// queue is SendRaw, and also gives the frame's place in the queue (outbox.push).
func (s *Session) queue(payload []byte) (uint64, error) {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	frame, err := jamframe.Encode(s.channel.Tx, payload)
	if err != nil {
		return 0, err
	}
	place, err := s.out.push(frame)
	if errors.Is(err, errBackedUp) {
		frames, size := s.out.waiting()
		s.Warnf("[!] %d frames (%d bytes) wait for a client that does not read, dropping the client", frames, size)
		s.Disconnect()
		return 0, net.ErrClosed
	}
	return place, err
}

// writeLoop writes the queued frames to the connection, each under writeTimeout, until the session is closed. A write
// that fails or times out drops the client; it may have written part of a frame.
func (s *Session) writeLoop(ctx context.Context) error {
	defer s.Disconnect()
	free, last := float64(writeBurst), time.Now()
	for {
		frame, ok := s.out.next()
		if !ok {
			return nil
		}
		for part := range slices.Chunk(frame, sendpace.Slice) {
			now := time.Now()
			free, last = min(free+now.Sub(last).Seconds()*writeRate, writeBurst), now
			if free >= float64(len(part)) {
				free -= float64(len(part))
			} else {
				largeSends.Wait(ctx, len(part))
			}
			_ = s.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
			_, err := s.conn.Write(part)
			if err == nil {
				continue
			}
			switch {
			case s.closed.Load(): // dropped from elsewhere: the write failed because of it
			case errors.Is(err, os.ErrDeadlineExceeded):
				s.Warnf("[!] A send blocked for %d s, dropping the client", int(writeTimeout.Seconds()))
			default:
				s.Warnf("[!] Could not write to the client, dropping it: %v", err)
			}
			return nil
		}
		s.out.written()
	}
}

// SendMsg queues one message.
func (s *Session) SendMsg(m content.Msg) bool { return s.Send(m.CRC, m.ID, m.Value) }

// SendAll queues the messages and returns how many were queued.
func (s *Session) SendAll(messages []content.Msg) int {
	sent := 0
	for _, m := range messages {
		if s.SendMsg(m) {
			sent++
		}
	}
	return sent
}

// PartyMessages is the party state, plus joining or leaving the party chat channel when that changed.
func (s *Session) PartyMessages() []content.Msg {
	social := s.Server.Social
	party := social.PartyOf(s.Account())
	return s.partyMessages(social.PartyState(party), party.ChatChannel(), len(party.Members) > 1)
}

func (s *Session) partyMessages(state, channel content.Message, inGroup bool) []content.Msg {
	messages := []content.Msg{{CRC: jamgroups.Party, ID: 20700, Value: state}}
	if inGroup && !sameChannel(s.PartyChannel, channel) {
		messages = append(messages, content.Msg{CRC: jamgroups.ChatIn, ID: 20402, Value: content.Message{"+0x78": channel}})
		s.PartyChannel = channel
	} else if !inGroup && s.PartyChannel != nil {
		messages = append(messages, content.Msg{CRC: jamgroups.ChatIn, ID: 20404, Value: content.Message{"+0x78": s.PartyChannel}})
		s.PartyChannel = nil
	}
	if s.Server.Social.OwnTag(s.Account()) != "" {
		messages = append(messages, s.OwnCard()...) // the party's state has the plain name
	}
	return messages
}

// OwnCard is the player's card for its own client, which draws the player's own chat lines with the name on it: marked in GM
// mode (services.OwnTag), else plain.
func (s *Session) OwnCard() []content.Msg {
	card := s.Server.Social.PlayerRecord(s.Account())
	if tag := s.Server.Social.OwnTag(s.Account()); tag != "" {
		card["+0x40"] = tag
	}
	return []content.Msg{{CRC: jamgroups.Lobby, ID: PlayerCard, Value: content.Message{"+0x78": card}},
		{CRC: jamgroups.Lobby, ID: NearbyPlayerGone, Value: content.Message{"+0x78": jamcodec.ID16(s.Account().ID)}}}
}

func sameChannel(a, b content.Message) bool {
	if a == nil || b == nil {
		return false
	}
	chanA, chanB := jamcodec.MessageAt(a, "+0x0"), jamcodec.MessageAt(b, "+0x0")
	return jamcodec.UintAt(chanA, "+0x0") == jamcodec.UintAt(chanB, "+0x0") &&
		jamcodec.UintAt(chanA, "+0x8") == jamcodec.UintAt(chanB, "+0x8") &&
		jamcodec.UintAt(a, "+0x10") == jamcodec.UintAt(b, "+0x10")
}

// PushState refreshes the client after its profile was changed from outside the session: card, party,
// currencies, collection, events. granted are items the change gave the player. The collection screen counts an
// item only when it arrives as an unlock (24901), not when it is already in the owned list.
func (s *Session) PushState(granted []uint64) {
	if !s.LoggedIn() {
		return
	}
	c := s.Server.Content
	profile := s.Profile()
	earned := c.Celebrations.ClaimRewards(profile)
	// An event switched on greets the player at once. Its box goes out with the others in live messages (24302).
	greetings, gifts, _ := c.Celebrations.Greet(profile, s.Ident().Patched)
	if len(earned) > 0 || len(greetings) > 0 {
		s.Save()
	}
	live, err := c.LiveMessages(profile, s.Ident())
	if err != nil {
		s.Warnf("[!] Live update failed: %v", err)
		return
	}
	messages := WithoutPartyState(live)
	messages = append(messages, s.PartyMessages()...)
	for _, guid := range append(append(append([]uint64(nil), granted...), earned...), gifts...) {
		messages = append(messages, c.Collection.UnlockGranted(guid))
	}
	messages = append(messages, greetings...)
	sent := s.SendAll(messages)
	summary := fmt.Sprintf("[>>>] Live update: %d messages", sent)
	if len(earned) > 0 {
		summary += fmt.Sprintf(", %d challenge rewards", len(earned))
	}
	if len(greetings) > 0 {
		summary += fmt.Sprintf(", %d event greetings", len(greetings))
	}
	s.Logf("%s", summary)
}

// Run serves the client until it disconnects. The writer that sends what the handlers queue runs until then.
func (s *Session) Run() {
	defer s.cleanup()
	defer s.endTasks()
	s.Go("the writer", s.writeLoop)
	if err := s.receiveLoop(); err != nil && !s.closed.Load() {
		s.Logf("Client disconnected: %v", err)
	}
}

type sessionFrameReader struct {
	cipher interface{ Crypt([]byte) []byte }
	buf    []byte
	err    error
}

func (r *sessionFrameReader) push(data []byte) {
	if r.err != nil || len(data) == 0 {
		return
	}
	r.buf = append(r.buf, r.cipher.Crypt(append([]byte(nil), data...))...)
}

func (r *sessionFrameReader) next(limit int) ([]byte, bool) {
	if r.err != nil || len(r.buf) < 3 {
		return nil, false
	}
	size := int(r.buf[0])<<16 | int(r.buf[1])<<8 | int(r.buf[2])
	if limit > 0 && size > limit {
		r.err = fmt.Errorf("%w: %d bytes, the limit is %d", jamframe.ErrFrameTooLong, size, limit)
		r.buf = nil
		return nil, false
	}
	if len(r.buf) < 3+size {
		return nil, false
	}
	frame := append([]byte(nil), r.buf[3:3+size]...)
	r.buf = r.buf[3+size:]
	if len(r.buf) == 0 {
		r.buf = nil
	}
	return frame, true
}

func (s *Session) frameLimit() int {
	maxFrame := s.Server.Settings.MaxFrame
	if maxFrame <= 0 {
		maxFrame = DefaultMaxFrame
	}
	if !s.LoggedIn() {
		return min(maxFrame, DefaultPreLoginMaxFrame)
	}
	return maxFrame
}

// isLargeFrameAllowed reports whether an authenticated message may use the full MaxFrame ceiling (1 MiB)
// rather than DefaultOrdinaryMaxFrame (64 KiB): bulk routes and Workshop/Custom Game settings & script uploads.
func (s *Session) isLargeFrameAllowed(crc, msgID uint32) bool {
	if s.Server.Router != nil && s.Server.Router.Bulk(crc, msgID) {
		return true
	}
	switch crc {
	case jamgroups.GameRequest:
		return msgID == 24008 || msgID == 24012 || msgID == 24013
	case jamgroups.CustomLaunch:
		return msgID >= 40802 && msgID <= 40807
	}
	return false
}

func (s *Session) receiveLoop() error {
	reader := sessionFrameReader{cipher: s.channel.Rx}
	buf := make([]byte, 16<<10)
	lastKeepAlive := time.Now()
	loginBy := time.Now().Add(s.Server.Settings.LoginTimeout)
	for {
		wake := time.Now().Add(pollInterval)
		if !s.LoggedIn() {
			if !time.Now().Before(loginBy) {
				return fmt.Errorf("no login within %v of the handshake", s.Server.Settings.LoginTimeout)
			}
			if loginBy.Before(wake) {
				wake = loginBy
			}
		}
		s.conn.SetReadDeadline(wake)
		n, err := s.conn.Read(buf)
		if n > 0 {
			reader.push(buf[:n])
			for {
				frame, ok := reader.next(s.frameLimit())
				if !ok {
					break
				}
				if s.closed.Load() {
					return nil
				}
				s.frame(frame, &lastKeepAlive)
			}
			if err := reader.err; err != nil {
				return err
			}
		}
		if err == nil {
			continue
		}
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			if time.Since(lastKeepAlive) > keepAliveEvery {
				s.sendControl(jamframe.Pong)
				lastKeepAlive = time.Now()
			}
			continue
		}
		if errors.Is(err, io.EOF) {
			s.Logf("Client closed socket.")
			return nil
		}
		return err
	}
}

func (s *Session) frame(frame []byte, lastKeepAlive *time.Time) {
	if len(frame) < 2 {
		return
	}
	wire, offset := frame[0], frame[1]
	switch {
	case wire != jamframe.ControlWire:
		s.dispatch(int(wire), uint32(offset), frame[2:])
	case offset == jamframe.Announce:
		if !s.takeRequest(time.Now(), 0, uint32(offset)) {
			return
		}
		s.announces++
		if s.announces > maxAnnouncesPerConn {
			s.Warnf("[!] Too many protocol announcements (%d), disconnecting", s.announces)
			s.Disconnect()
			return
		}
		groups, err := jamframe.ParseAnnouncement(frame)
		if err != nil {
			s.Warnf("[!] Bad announcement: %v", err)
			return
		}
		if len(groups) > maxAnnounceGroups {
			s.Warnf("[!] Announcement has %d protocol groups (limit %d), disconnecting", len(groups), maxAnnounceGroups)
			s.Disconnect()
			return
		}
		s.Announce(groups)
		s.sendControl(jamframe.Connected)
		s.Logf("[>>>] Sent CONNECTED")
	case offset == jamframe.Ping:
		if !s.takeRequest(time.Now(), 0, uint32(offset)) {
			return
		}
		*lastKeepAlive = time.Now()
		s.sendControl(jamframe.Pong)
	default:
		s.takeRequest(time.Now(), 0, uint32(offset))
	}
}

func (s *Session) sendControl(payload []byte) {
	if err := s.SendRaw(payload); err != nil && !errors.Is(err, net.ErrClosed) {
		s.Warnf("[!] Could not send a control frame: %v", err)
	}
}

// CustomLaunchDropped is the count of missed upload messages on this session, read by its handlers.
func (s *Session) CustomLaunchDropped() uint64 { return s.customLaunchDropped }

// TakeRulePartsDropped is how many of the Workshop editor's rule parts (24012) this session missed since the last call.
func (s *Session) TakeRulePartsDropped() int {
	n := s.rulePartsDropped
	s.rulePartsDropped = 0
	return n
}

// dispatch decodes a message and runs its handler. The log shows a message by its group, id and length, never its
// body.
func (s *Session) dispatch(wire int, offset uint32, body []byte) {
	srv := s.Server
	s.annMu.RLock()
	crc, known := s.crcAt[wire]
	s.annMu.RUnlock()
	var (
		base uint32
		err  error
	)
	if known && srv.Schemas != nil {
		base, err = srv.Schemas.Base(crc)
	}
	if !known || srv.Schemas == nil || err != nil {
		if !s.takeRequest(time.Now(), crc, offset) {
			return
		}
		s.Logf("[<<<] wire=%d offset=%d len=%d (unknown protocol)", wire, offset, len(body))
		return
	}
	msgID := base + offset
	if !s.LoggedIn() && msgID != LoginMessage {
		if !s.takeRequest(time.Now(), crc, msgID) {
			return
		}
		s.Logf("[<<<] %08X/%d (wire %d) len=%d, rejected before login", crc, msgID, wire, len(body))
		return
	}
	ordinaryLimit := min(s.frameLimit(), DefaultOrdinaryMaxFrame)
	if !s.isLargeFrameAllowed(crc, msgID) && len(body)+2 > ordinaryLimit {
		s.Warnf("[!] %08X/%d len=%d exceeds ordinary frame limit (%d), dropped", crc, msgID, len(body)+2, ordinaryLimit)
		return
	}
	dispatched := false
	if crc == jamgroups.CustomLaunch && msgID >= 40802 && msgID <= 40807 {
		defer func() {
			if !dispatched {
				s.customLaunchDropped++
			}
		}()
	}
	if crc == jamgroups.GameRequest && msgID == 24012 {
		defer func() {
			if !dispatched {
				s.rulePartsDropped++
			}
		}()
	}
	if srv.Router.Bulk(crc, msgID) {
		if !s.takeBulk(time.Now()) {
			return
		}
	} else if !s.takeRequest(time.Now(), crc, msgID) {
		return
	}
	if srv.Router.FansOut(crc, msgID) && !s.takeFanOut(crc, msgID, time.Now()) {
		return
	}
	isIntegrity := jamgroups.IsTelemetry(crc) && integrityReport(msgID)
	if isIntegrity && (!srv.Settings.IntegrityEnabled() || !s.IntegrityConsented()) {
		s.Logf("[<<<] %08X/%d len=%d ignored", crc, msgID, len(body))
		return
	}
	var value jamcodec.Message
	if !s.LoggedIn() {
		const (
			preLoginMaxNodes = 8192
			preLoginMaxBytes = 256 << 10
		)
		value, err = srv.Schemas.DecodeLimited(crc, msgID, body, true, preLoginMaxNodes, preLoginMaxBytes)
	} else {
		value, err = srv.Schemas.Decode(crc, msgID, body, true)
	}
	if err != nil {
		s.Logf("[<<<] %08X/%d len=%d undecodable", crc, msgID, len(body))
		value = nil
	}
	// Never capture raw integrity report payloads (they can contain local machine paths or handle lists).
	if !isIntegrity {
		s.capture(crc, msgID, body, value)
	}
	if jamgroups.IsTelemetry(crc) {
		if value == nil {
			return
		}
		var account string
		if a := s.Account(); a != nil {
			account = a.Name
		}
		if isIntegrity {
			s.handleIntegrityReport(account, msgID, value)
			return
		}
		name, named := reportName(msgID, value)
		report := telemetry.Report{Source: "lobby", Account: account, Name: name, ID: msgID, Value: named}
		srv.Telemetry.Add(report)
		return
	}
	handler := srv.Router.Get(crc, msgID)
	if handler == nil || value == nil {
		s.Logf("[<<<] %08X/%d (wire %d) len=%d, not handled", crc, msgID, wire, len(body))
		return
	}
	if msgID == LoginMessage && srv.LoginLookup != nil { // the account's disk reads and writes, without the turn and the lock
		var after func()
		srv.lookupTurn.Lock()
		tasks.Contain(s, "the login's lookup", func() { after = srv.LoginLookup(s, value) })
		srv.lookupTurn.Unlock()
		if after != nil {
			defer tasks.Contain(s, "the login's lookup", after)
		}
	}
	dispatched = true
	s.run(crc, msgID, handler, value)
}

// takeRequest spends a token of the session's request bucket and reports whether it had one. A request without a token is
// dropped before it is decoded; a session that has had Settings.RequestDropLimit dropped is closed. The log names the
// dropped message (crc, msgID), so that a lost part of a custom game's settings can be traced to its sender.
func (s *Session) takeRequest(now time.Time, crc, msgID uint32) bool {
	st := s.Server.Settings
	if s.reqAt.IsZero() {
		s.reqTokens, s.reqAt = float64(st.RequestBurst), now
	}
	if dt := now.Sub(s.reqAt).Seconds(); dt > 0 {
		s.reqTokens = min(s.reqTokens+dt*st.RequestRate, float64(st.RequestBurst))
		s.reqAt = now
	}
	if s.reqTokens >= 1 {
		s.reqTokens--
		return true
	}
	s.reqDropped++
	if n := s.reqDropped; n&(n-1) == 0 {
		s.Warnf("[!] request dropped: more than %d at once or %g a second (%d dropped so far; this one %08X/%d)", st.RequestBurst, st.RequestRate, n, crc, msgID)
	}
	if s.reqDropped >= st.RequestDropLimit {
		s.Warnf("[!] closing the connection: %d requests dropped", s.reqDropped)
		s.conn.Close()
	}
	return false
}

// takeBulk spends a token of the session's bulk bucket (BulkBurst, BulkRate); a message without one is dropped.
func (s *Session) takeBulk(now time.Time) bool {
	if s.bulkAt.IsZero() {
		s.bulkTokens, s.bulkAt = BulkBurst, now
	}
	if dt := now.Sub(s.bulkAt).Seconds(); dt > 0 {
		s.bulkTokens = min(s.bulkTokens+dt*BulkRate, BulkBurst)
		s.bulkAt = now
	}
	if s.bulkTokens >= 1 {
		s.bulkTokens--
		return true
	}
	if s.bulkDropped++; s.bulkDropped&(s.bulkDropped-1) == 0 {
		s.Warnf("[!] bulk message dropped: more than %d at once or %g a second (%d dropped so far)", int(BulkBurst), BulkRate, s.bulkDropped)
	}
	return false
}

// takeIntegrity rate-limits expensive 38201 integrity blob decoding per session.
func (s *Session) takeIntegrity(now time.Time) bool {
	if s.integrityAt.IsZero() {
		s.integrityTokens, s.integrityAt = integrityBurst, now
	}
	if dt := now.Sub(s.integrityAt).Seconds(); dt > 0 {
		s.integrityTokens = min(s.integrityTokens+dt*integrityRate, integrityBurst)
		s.integrityAt = now
	}
	if s.integrityTokens >= 1 {
		s.integrityTokens--
		return true
	}
	return false
}

// VoiceAskKinds are the kinds of voice credentials requests a session is bounded in: logins (51400) and channels (51401).
const VoiceAskKinds = 2

// VoiceAskBurst requests of each kind in any VoiceAskWindow are what a session is answered: the client asks for its
// login once and for a channel as it joins one.
const (
	VoiceAskBurst  = 10
	VoiceAskWindow = time.Minute
)

// TakeVoiceAsk reports whether the session's voice credentials request of kind (0 a login, 1 a channel) may be answered
// now, VoiceAskBurst of each kind in any VoiceAskWindow, and, when not, whether the refusal is due to be logged (once a
// VoiceAskWindow, so that the refusals cannot fill the log).
func (s *Session) TakeVoiceAsk(kind int, now time.Time) (ok, log bool) {
	recent := s.voiceAsks[kind][:0]
	for _, at := range s.voiceAsks[kind] {
		if now.Sub(at) < VoiceAskWindow {
			recent = append(recent, at)
		}
	}
	s.voiceAsks[kind] = recent
	if len(recent) < VoiceAskBurst {
		s.voiceAsks[kind] = append(recent, now)
		return true, false
	}
	if now.Sub(s.voiceToldAt[kind]) < VoiceAskWindow {
		return false, false
	}
	s.voiceToldAt[kind] = now
	return false, true
}

// TakeChat reports whether the session may send a chat line or a whisper now: Settings.ChatBurst of them in any
// Settings.ChatWindow. One past it is not sent.
func (s *Session) TakeChat(now time.Time) bool {
	st := s.Server.Settings
	recent := s.chat[:0]
	for _, at := range s.chat {
		if now.Sub(at) < st.ChatWindow {
			recent = append(recent, at)
		}
	}
	if len(recent) >= st.ChatBurst {
		s.chat = recent
		return false
	}
	s.chat = append(recent, now)
	return true
}

// takeFanOut reports whether a request of a handler that sends to other players' sessions is within the session's bound,
// Settings.FanOutBurst of them in any FanOutWindow, and counts it when it is. One past the bound is dropped before it is
// decoded: counted, and logged the first time and at each power of two.
func (s *Session) takeFanOut(crc, msgID uint32, now time.Time) bool {
	settings := s.Server.Settings
	recent := s.fanOut[:0]
	for _, at := range s.fanOut {
		if now.Sub(at) < settings.FanOutWindow {
			recent = append(recent, at)
		}
	}
	if len(recent) < settings.FanOutBurst {
		s.fanOut = append(recent, now)
		return true
	}
	s.fanOut = recent
	s.fanOutDropped++
	if n := s.fanOutDropped; n&(n-1) == 0 {
		s.Warnf("[!] %08X/%d dropped: more than %d requests that reach other players in %v (%d dropped so far)",
			crc, msgID, settings.FanOutBurst, settings.FanOutWindow, n)
	}
	return false
}

// run calls a handler under the state lock, so changes from outside the sessions and message handlers take turns
// on the same profile. A handler that fails is logged and the session goes on. The profile write the handler left
// (SaveLater) is made after the lock, and after a login's turn.
func (s *Session) run(crc, msgID uint32, handler Handler, value jamcodec.Message) {
	defer func() {
		if a := s.Account(); a != nil {
			a.WriteLater()
		}
	}()
	if msgID == LoginMessage {
		// A login takes milliseconds under the state lock. Logins queue here, so a wave of them keeps one at the lock,
		// and another player's message waits for that one and not for the wave.
		s.Server.loginTurn.Lock()
		defer s.Server.loginTurn.Unlock()
	}
	s.Server.LockState()
	defer s.Server.UnlockState()
	defer func() {
		if r := recover(); r != nil {
			s.Server.log().Warnf("[lobby #%d] Handler for %08X/%d failed: %s\n%s", s.ConnID, crc, msgID,
				(&tasks.Panic{Value: r}).Error(), tasks.Stack())
		}
	}()
	handler(s, value)
}

// cleanup takes the player out of the queue and the party, and tells the others it left. It runs under the state lock,
// as a handler does: the parties, the profiles and the sessions' group finder state it reads and changes belong to that
// lock, and a new login of the account registers under it, so it comes wholly before this session's check that it is
// still the account's and its unregistering, or wholly after.
func (s *Session) cleanup() {
	s.SetLoggedIn(false)
	srv := s.Server
	account := s.Account()
	if account == nil {
		return
	}
	srv.LockState()
	save := false
	defer func() {
		srv.UnlockState()
		if save {
			account.WriteLater()
		}
	}()
	if current, ok := srv.Social.SessionOf(account.ID); !ok || current != services.Session(s) {
		return
	}
	if srv.Matchmaker != nil {
		party := srv.Social.PartyOf(account)
		if srv.QueueLeaving != nil {
			srv.QueueLeaving(s, party)
		} else {
			srv.Matchmaker.Cancel(party)
		}
	}
	srv.Social.Unregister(account.ID)
	delete(srv.VoiceChannels, account.ID)
	if account.Status != content.StatusOffline {
		account.Profile.LastOnline = srv.Now().Unix()
	}
	s.SaveLater()
	save = true
	if srv.RoomLeaving != nil {
		if party := srv.Social.PartyIfAny(account); party != nil && party.Custom != nil {
			srv.RoomLeaving(account.ID, party)
		} else if room := srv.Social.GuestRoom(account); room != nil {
			srv.RoomLeaving(account.ID, room)
		}
	}
	if party := srv.Social.Leave(account); party != nil {
		if party.Custom != nil {
			party.Custom.RemoveGuest(account) // the room too, which Leave keeps a player of the room's match in as a guest
		}
		srv.NotifyParty(party)
		before := party.RoomMembers()
		owner := srv.Social.HandOverRoom(party)
		if owner != party {
			srv.NotifyParty(owner)
			if srv.RoomHandedOver != nil {
				srv.RoomHandedOver(owner, before)
			}
		}
		if owner.Custom != nil && srv.RoomChanged != nil {
			srv.RoomChanged(owner)
		}
	}
	// A guest of a custom game room gives up its place; the room's roster shows it at its next change.
	if room := srv.Social.GuestRoom(account); room != nil {
		room.Custom.RemoveGuest(account)
		if srv.RoomChanged != nil {
			srv.RoomChanged(room)
		}
	}
	srv.NotifyFriends(account)
}

// Go runs f on its own goroutine, owned by the session: ctx ends with the connection, Run waits for f, and an
// error f returns is logged unless the connection ended first. A panic in f is always logged, and ends only f.
func (s *Session) Go(name string, f func(ctx context.Context) error) {
	s.tasks.Add(1)
	go func() {
		defer s.tasks.Done()
		var err error
		if tasks.Contain(s, name, func() { err = f(s.ctx) }) {
			return
		}
		if err != nil && s.ctx.Err() == nil {
			s.Warnf("[!] %s stopped: %v", name, err)
		}
	}()
}

// GoOnce is Go for a task a session has once in its life: it starts f unless a task of that name was started before.
func (s *Session) GoOnce(name string, f func(ctx context.Context) error) {
	if _, started := s.once.LoadOrStore(name, true); !started {
		s.Go(name, f)
	}
}

// endTasks ends the goroutines started with Go and waits for them. A client that left on its own still gets what was
// queued for it, for as long as one write may take; the writer ends with the connection.
func (s *Session) endTasks() {
	s.stop()
	if !s.closed.Load() {
		s.out.drain(writeTimeout)
	}
	s.Disconnect()
	s.tasks.Wait()
}

// CutText is text cut to at most max runes.
func CutText(text string, max int) string {
	if len(text) <= max { // a rune has at least one byte
		return text
	}
	n := 0
	for i := range text {
		if n == max {
			return text[:i]
		}
		n++
	}
	return text
}
