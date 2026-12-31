// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"openwatch/internal/jamframe"
	"openwatch/internal/jamgroups"
	"openwatch/internal/jamhandshake"
	"openwatch/internal/launcher"
	"openwatch/internal/logx"
	"openwatch/internal/replays"
	"openwatch/internal/signon"
	"openwatch/internal/tasks"
)

const (
	lobbyProxyMaxReferrals     = 32
	lobbyProxyReferralTTL      = 24 * time.Hour
	lobbyProxyMaxC2SFrame      = 1 << 20 // 1 MiB
	lobbyProxyMaxS2CFrame      = 4 << 20 // 4 MiB
	lobbyProxyMaxAnnounces     = 4
	lobbyProxyMaxAnnounceGroup = 255
	lobbyProxyMaxConns         = 32
	lobbyProxyDialTimeout      = 15 * time.Second
	lobbyProxyWriteTimeout     = 15 * time.Second

	// Dynamic config (36600) keys legitimately sent by OpenWatch (internal/content/menu.go).
	configKeySubtitles uint32 = 0x45D4C9FB
	configKeyMenuHero  uint32 = 0x87053C32
)

// lobbyVoicePolicy captures the exact voice endpoints approved by withVoice for validating 51500/51501 messages.
type lobbyVoicePolicy struct {
	Enabled     bool
	Builtin     bool
	BuiltinAddr netip.Addr
	PublicHost  string
	HTTPPort    int
	VivoxNames  []string
	VivoxPort   int
}

// lobbyProxyPolicy controls strict S->C and C->S Lobby JAM filtering inside OpenWatchLauncher.
type lobbyProxyPolicy struct {
	UpstreamLobby        string
	AllowedGameEndpoints []netip.AddrPort
	ReplayRoot           string
	Voice                lobbyVoicePolicy
	IntegrityConsented   bool
	IntegrityScope       signon.IntegrityScope
	BlobKey              []byte // optional override for tests; nil uses jamhandshake.DefaultStateBlobKey()
}

type allowedJAMGroup struct {
	base     uint32
	prefixed bool
	offsets  map[byte]bool
}

func makeOffsets(offs ...byte) map[byte]bool {
	m := make(map[byte]bool, len(offs))
	for _, o := range offs {
		m[o] = true
	}
	return m
}

// strictS2CAllowlist enumerates the exact 162 legitimate S->C (groupCRC, offset) pairs across 37 named groups.
// Explicitly EXCLUDES:
//   - Lobby 20820 (offset 20, pre-RSA Warden WMP\0 heap-buffer-overflow RCE)
//   - Lobby 20819 (offset 19, SetWindowDisplayAffinity capture blackout + color shift)
//   - Data 38301 (offset 1, remote runCommand)
//   - Friends 27103/27104 (news/webview blobs), Store 26401..26408, Config 36605, Handoff 20601/20602
//   - Unused S->C groups (Clubs, VirtualCurrency, BlizzardInventory)
//   - All 24 C->S groups, all 4 telemetry groups, and all 19 undocumented/UNKNOWN JAM groups.
var strictS2CAllowlist = map[uint32]allowedJAMGroup{
	jamgroups.ChatIn:          {base: 20400, offsets: makeOffsets(0, 1, 2, 4)},
	jamgroups.InConnect:       {base: 20500, offsets: makeOffsets(0, 2, 3, 4, 5)},
	jamgroups.Handoff:         {base: 20600, offsets: makeOffsets(0)},
	jamgroups.Party:           {base: 20700, offsets: makeOffsets(0, 1, 3, 4, 5)},
	jamgroups.Lobby:           {base: 20800, offsets: makeOffsets(2, 3, 5, 6, 7, 9, 11, 12, 13, 14, 16, 17, 21, 22)},
	jamgroups.CustomGames:     {base: 23300, offsets: makeOffsets(0, 1, 2, 3, 4, 5, 6, 7, 10, 11, 12, 13, 14, 15, 16, 17, 19, 20)},
	jamgroups.ProgressionIn:   {base: 24300, offsets: makeOffsets(0, 1, 2, 4, 5, 6, 7, 8, 9, 13)},
	jamgroups.HeroCatalog:     {base: 24900, offsets: makeOffsets(0, 1, 2)},
	jamgroups.Store:           {base: 26400, offsets: makeOffsets(0, 4)},
	jamgroups.Friends:         {base: 27100, offsets: makeOffsets(0, 5, 6, 7, 8, 10, 11, 12, 13, 14, 16, 17)},
	jamgroups.ModeRules:       {base: 27200, offsets: makeOffsets(2)},
	jamgroups.Achievements:    {base: 28000, offsets: makeOffsets(1, 2)},
	jamgroups.PlatformFriends: {base: 31800, offsets: makeOffsets(1)},
	jamgroups.Ping:            {base: 35500, offsets: makeOffsets(0)},
	jamgroups.Ranked:          {base: 36300, offsets: makeOffsets(0, 1, 2, 13)},
	jamgroups.Config:          {base: 36600, offsets: makeOffsets(0, 2, 3)},
	jamgroups.Data:            {base: 38300, offsets: makeOffsets(0)}, // deep-checked on consent & scope
	jamgroups.Events:          {base: 38900, offsets: makeOffsets(0, 1, 2)},
	jamgroups.Profiles:        {base: 39000, offsets: makeOffsets(0, 1, 2)},
	jamgroups.Arcade:          {base: 39800, offsets: makeOffsets(0, 1, 2, 3, 4, 6, 7, 10)},
	jamgroups.GameBrowser:     {base: 40600, prefixed: true, offsets: makeOffsets(0, 1, 2, 3, 4)},
	jamgroups.CustomPresets:   {base: 40900, offsets: makeOffsets(0, 1, 2, 3, 4, 5, 6, 12, 13, 14, 15)},
	jamgroups.Restrictions:    {base: 41600, offsets: makeOffsets(4, 5)},
	jamgroups.Tournaments:     {base: 42400, offsets: makeOffsets(2)},
	jamgroups.Letters:         {base: 43000, offsets: makeOffsets(0)},
	jamgroups.OWLLive:         {base: 43200, offsets: makeOffsets(0)},
	jamgroups.Queue:           {base: 44200, offsets: makeOffsets(1, 2)},
	jamgroups.Voice:           {base: 51500, offsets: makeOffsets(0, 1, 2)},
	jamgroups.Replays:         {base: 51800, offsets: makeOffsets(0, 1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 17, 19)},
	jamgroups.Endorsements:    {base: 52000, offsets: makeOffsets(0, 2, 3, 4, 6, 7)},
	jamgroups.Groups:          {base: 52300, prefixed: true, offsets: makeOffsets(0, 1, 2)},
	jamgroups.MatchLobby:      {base: 53000, offsets: makeOffsets(0, 1, 2, 3)},
	jamgroups.Permissions:     {base: 55500, prefixed: true, offsets: makeOffsets(0)},
	jamgroups.QueueWaits:      {base: 56200, offsets: makeOffsets(0)},
	jamgroups.NameReply:       {base: 58300, offsets: makeOffsets(1)},
	jamgroups.Passes:          {base: 58500, offsets: makeOffsets(1)},
	jamgroups.Migration:       {base: 59900, offsets: makeOffsets(2)},
}

type storedReferral struct {
	keys      jamhandshake.Keys
	createdAt time.Time
}

// lobbyProxy runs a local TCP JAM filtering proxy on 127.0.0.1:<ephemeral> so the game client never opens a direct
// TCP connection to an untrusted remote lobby server.
type lobbyProxy struct {
	listener net.Listener
	addr     netip.AddrPort
	upstream netip.AddrPort
	admit    func(net.Conn) error
	policy   lobbyProxyPolicy
	log      logx.Logger
	cancel   context.CancelFunc
	sem      chan struct{}

	mu        sync.Mutex
	referrals map[uint64]storedReferral
	order     []uint64

	warnLimit logx.Limiter
	wg        sync.WaitGroup
}

func startLobbyProxy(ctx context.Context, admit func(net.Conn) error, policy lobbyProxyPolicy, log logx.Logger) (*lobbyProxy, error) {
	upAP, err := netip.ParseAddrPort(policy.UpstreamLobby)
	if err != nil || !upAP.Addr().Is4() || upAP.Port() == 0 {
		return nil, fmt.Errorf("lobby proxy: invalid upstream lobby address %q", policy.UpstreamLobby)
	}
	l, err := net.Listen("tcp4", net.JoinHostPort(signon.Loopback, "0"))
	if err != nil {
		return nil, fmt.Errorf("lobby proxy: listen: %w", err)
	}
	localAP, err := netip.ParseAddrPort(l.Addr().String())
	if err != nil {
		l.Close()
		return nil, err
	}
	lpCtx, lpCancel := context.WithCancel(ctx)
	lp := &lobbyProxy{
		listener:  l,
		addr:      localAP,
		upstream:  netip.AddrPortFrom(upAP.Addr().Unmap(), upAP.Port()),
		admit:     admit,
		policy:    policy,
		log:       log,
		cancel:    lpCancel,
		sem:       make(chan struct{}, lobbyProxyMaxConns),
		referrals: make(map[uint64]storedReferral),
	}
	lp.wg.Add(1)
	go func() {
		defer lp.wg.Done()
		lp.serve(lpCtx)
	}()
	return lp, nil
}

func (lp *lobbyProxy) Addr() string { return lp.addr.String() }
func (lp *lobbyProxy) Port() int    { return int(lp.addr.Port()) }

func (lp *lobbyProxy) Close() {
	lp.cancel()
	lp.listener.Close()
	lp.wg.Wait()
}

// Register validates hostv4 against the signed Welcome.Lobby endpoint and caches (cid, keys) for the game's lobby dial.
func (lp *lobbyProxy) Register(cid uint64, keys [4][64]byte, hostv4 string) error {
	ap, err := netip.ParseAddrPort(hostv4)
	if err != nil || !ap.Addr().Is4() || ap.Port() == 0 {
		return fmt.Errorf("invalid lobby hostv4 %q", hostv4)
	}
	norm := netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
	if norm != lp.upstream {
		return fmt.Errorf("referral lobby %s does not match Welcome.Lobby %s", norm, lp.upstream)
	}
	var jk jamhandshake.Keys = keys
	var zero [64]byte
	for i := range jk {
		if bytes.Equal(jk[i][:], zero[:]) {
			return fmt.Errorf("referral key k%d is all zero", i)
		}
		for j := range i {
			if bytes.Equal(jk[i][:], jk[j][:]) {
				return fmt.Errorf("referral key k%d duplicates k%d", i, j)
			}
		}
	}

	now := time.Now()
	lp.mu.Lock()
	defer lp.mu.Unlock()
	lp.pruneLocked(now)
	if _, exists := lp.referrals[cid]; !exists {
		if len(lp.order) >= lobbyProxyMaxReferrals {
			oldest := lp.order[0]
			lp.order = lp.order[1:]
			delete(lp.referrals, oldest)
		}
		lp.order = append(lp.order, cid)
	}
	lp.referrals[cid] = storedReferral{keys: jk, createdAt: now}
	return nil
}

func (lp *lobbyProxy) lookup(cid uint64) (jamhandshake.Keys, error) {
	now := time.Now()
	lp.mu.Lock()
	defer lp.mu.Unlock()
	lp.pruneLocked(now)
	entry, ok := lp.referrals[cid]
	if !ok {
		return jamhandshake.Keys{}, errors.New("unknown connection id")
	}
	return entry.keys, nil
}

func (lp *lobbyProxy) pruneLocked(now time.Time) {
	kept := lp.order[:0]
	for _, cid := range lp.order {
		if entry, ok := lp.referrals[cid]; ok && now.Sub(entry.createdAt) < lobbyProxyReferralTTL {
			kept = append(kept, cid)
		} else {
			delete(lp.referrals, cid)
		}
	}
	lp.order = kept
}

func (lp *lobbyProxy) warnDropped(key, format string, args ...any) {
	if lp.log == nil {
		return
	}
	if n := lp.warnLimit.Hit(key); n > 0 {
		lp.log.Warnf("[lobby-filter] "+format+" (x%d)", append(args, n)...)
	}
}

func (lp *lobbyProxy) serve(ctx context.Context) {
	stop := context.AfterFunc(ctx, func() { lp.listener.Close() })
	defer stop()
	for {
		conn, err := lp.listener.Accept()
		if err != nil {
			return
		}
		select {
		case lp.sem <- struct{}{}:
		default:
			lp.warnDropped("conn_limit", "refused local lobby connection: max %d concurrent connections reached", lobbyProxyMaxConns)
			conn.Close()
			continue
		}
		lp.wg.Add(1)
		go func() {
			defer func() {
				<-lp.sem
				lp.wg.Done()
			}()
			defer conn.Close()
			tasks.Contain(lp.log, "lobby proxy connection", func() {
				lp.handleConn(ctx, conn)
			})
		}()
	}
}

func (lp *lobbyProxy) handleConn(ctx context.Context, clientConn net.Conn) {
	stopClient := context.AfterFunc(ctx, func() { clientConn.Close() })
	defer stopClient()

	if lp.admit != nil {
		if err := lp.admit(clientConn); err != nil {
			lp.warnDropped("admit", "refused local lobby connection from %s: %v", clientConn.RemoteAddr(), err)
			return
		}
	}

	blobKey := lp.policy.BlobKey
	if len(blobKey) == 0 {
		blobKey = jamhandshake.DefaultStateBlobKey()
	}
	if len(blobKey) != jamhandshake.StateBlobKeySize {
		if lp.log != nil {
			lp.log.Warnf("[lobby-filter] Refusing lobby connection: %v", jamhandshake.ErrNoStateBlobKey)
		}
		return
	}

	var upConn net.Conn
	var upCh *jamhandshake.Channel
	var stopUp func() bool
	defer func() {
		if stopUp != nil {
			stopUp()
		}
		if upConn != nil {
			upConn.Close()
		}
	}()

	downH := jamhandshake.New()
	downH.Address = lp.addr
	downH.BlobKey = blobKey

	downCh, err := downH.ServerWithSeq(clientConn, lp.lookup, func(cid uint64, keys jamhandshake.Keys) (uint32, error) {
		dialer := net.Dialer{Timeout: lobbyProxyDialTimeout}
		c, dialErr := dialer.DialContext(ctx, "tcp4", lp.upstream.String())
		if dialErr != nil {
			return 0, fmt.Errorf("dial upstream lobby %s: %w", lp.upstream, dialErr)
		}
		stopDial := context.AfterFunc(ctx, func() { c.Close() })
		cliH := jamhandshake.New()
		cliH.BlobKey = blobKey
		ch, hsErr := cliH.Client(c, cid, keys)
		if hsErr != nil {
			stopDial()
			c.Close()
			return 0, fmt.Errorf("upstream lobby handshake: %w", hsErr)
		}
		upConn, upCh, stopUp = c, ch, stopDial
		return ch.Seq, nil
	})
	if err != nil {
		if ctx.Err() == nil && lp.log != nil {
			lp.log.Warnf("[lobby-filter] Handshake failed: %v", err)
		}
		return
	}

	if lp.log != nil {
		lp.log.Infof("[lobby-filter] Proxying authenticated lobby session (cid=%#x) to %s", downCh.CID, lp.upstream)
	}
	lp.pumpJAM(clientConn, downCh, upConn, upCh)
}

type jamWireState struct {
	mu        sync.RWMutex
	wireToCRC map[byte]uint32
	announces int
}

func (st *jamWireState) setGroups(groups []uint32) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.announces++
	if st.announces > lobbyProxyMaxAnnounces {
		return errors.New("too many Announce frames")
	}
	if len(groups) > lobbyProxyMaxAnnounceGroup {
		return errors.New("too many announced groups")
	}
	m := make(map[byte]uint32, len(groups))
	for i, crc := range groups {
		if i+1 > 255 {
			break
		}
		m[byte(i+1)] = crc
	}
	st.wireToCRC = m
	return nil
}

func (st *jamWireState) crcOf(wire byte) (uint32, bool) {
	st.mu.RLock()
	crc, ok := st.wireToCRC[wire]
	st.mu.RUnlock()
	return crc, ok
}

func (lp *lobbyProxy) pumpJAM(clientConn net.Conn, downCh *jamhandshake.Channel, upConn net.Conn, upCh *jamhandshake.Channel) {
	state := &jamWireState{}
	done := make(chan struct{}, 2)

	// Client -> Server loop
	go func() {
		defer func() {
			upConn.Close()
			clientConn.Close()
			done <- struct{}{}
		}()
		tasks.Contain(lp.log, "lobby proxy C->S", func() {
			reader := jamframe.NewLimitedReader(downCh.Rx, lobbyProxyMaxC2SFrame)
			buf := make([]byte, 32<<10)
			for {
				n, err := clientConn.Read(buf)
				if n > 0 {
					for _, frame := range reader.Feed(buf[:n]) {
						if !lp.allowC2SFrame(state, frame) {
							continue
						}
						enc, encErr := jamframe.Encode(upCh.Tx, frame)
						if encErr != nil {
							return
						}
						_ = upConn.SetWriteDeadline(time.Now().Add(lobbyProxyWriteTimeout))
						if _, wErr := upConn.Write(enc); wErr != nil {
							return
						}
					}
					if reader.Err() != nil {
						lp.warnDropped("c2s_limit", "closed lobby stream: %v", reader.Err())
						return
					}
				}
				if err != nil {
					return
				}
			}
		})
	}()

	// Server -> Client loop
	go func() {
		defer func() {
			clientConn.Close()
			upConn.Close()
			done <- struct{}{}
		}()
		tasks.Contain(lp.log, "lobby proxy S->C", func() {
			reader := jamframe.NewLimitedReader(upCh.Rx, lobbyProxyMaxS2CFrame)
			buf := make([]byte, 32<<10)
			for {
				n, err := upConn.Read(buf)
				if n > 0 {
					for _, frame := range reader.Feed(buf[:n]) {
						if !lp.allowS2CFrame(state, frame) {
							continue
						}
						enc, encErr := jamframe.Encode(downCh.Tx, frame)
						if encErr != nil {
							return
						}
						_ = clientConn.SetWriteDeadline(time.Now().Add(lobbyProxyWriteTimeout))
						if _, wErr := clientConn.Write(enc); wErr != nil {
							return
						}
					}
					if reader.Err() != nil {
						lp.warnDropped("s2c_limit", "closed lobby stream: %v", reader.Err())
						return
					}
				}
				if err != nil {
					return
				}
			}
		})
	}()

	<-done
	<-done
}

// allowC2SFrame updates wire->CRC mappings on Announce and drops unconsented or sensitive client telemetry.
func (lp *lobbyProxy) allowC2SFrame(state *jamWireState, frame []byte) bool {
	if len(frame) < 2 {
		return false
	}
	wire, offset := frame[0], frame[1]
	if wire == jamframe.ControlWire {
		switch offset {
		case jamframe.Announce:
			groups, err := jamframe.ParseAnnouncement(frame)
			if err != nil || state.setGroups(groups) != nil {
				lp.warnDropped("c2s_bad_announce", "dropped malformed C->S Announce")
				return false
			}
			return true
		case jamframe.Ping:
			return len(frame) == 2
		default:
			return false
		}
	}
	crc, ok := state.crcOf(wire)
	if !ok {
		return false
	}
	switch crc {
	case jamgroups.ClientReports:
		// Always drop 38200 (runCommand output) and 38203 (20819 reply).
		if offset == 0 || offset == 3 {
			lp.warnDropped(fmt.Sprintf("c2s_report_%d", offset), "blocked C->S ClientReports offset %d", offset)
			return false
		}
		// Drop 38201/38202 unless player explicitly consented to server integrity checks.
		if (offset == 1 || offset == 2) && !lp.policy.IntegrityConsented {
			lp.warnDropped("c2s_unconsented_integrity", "blocked unconsented C->S integrity report %d", 38200+int(offset))
			return false
		}
	case jamgroups.PingResults:
		// 35500 always has 0 data centers, so drop unsolicited 35600 ping results.
		return false
	}
	return true
}

// allowS2CFrame enforces the strict per-message S->C allowlist and deep body validators.
func (lp *lobbyProxy) allowS2CFrame(state *jamWireState, frame []byte) bool {
	if len(frame) < 2 {
		return false
	}
	wire := frame[0]
	if wire == jamframe.ControlWire {
		if len(frame) == 2 && (frame[1] == jamframe.Connected[1] || frame[1] == jamframe.Pong[1]) {
			return true
		}
		lp.warnDropped(fmt.Sprintf("s2c_ctrl_%d", frame[1]), "blocked disallowed S->C control frame offset=%d len=%d", frame[1], len(frame))
		return false
	}
	crc, ok := state.crcOf(wire)
	if !ok {
		lp.warnDropped(fmt.Sprintf("s2c_unannounced_%d", wire), "blocked S->C frame on unannounced wire %d", wire)
		return false
	}
	group, allowed := strictS2CAllowlist[crc]
	if !allowed {
		lp.warnDropped(fmt.Sprintf("s2c_group_%08x", crc), "blocked disallowed S->C JAM group 0x%08X", crc)
		return false
	}
	var offset byte
	var body []byte
	if group.prefixed {
		if len(frame) < 6 || frame[1] != 0 || frame[2] != 0 || frame[3] != 0 || frame[4] != 0 {
			lp.warnDropped(fmt.Sprintf("s2c_prefix_%08x", crc), "blocked malformed prefixed S->C frame on 0x%08X", crc)
			return false
		}
		offset, body = frame[5], frame[6:]
	} else {
		offset, body = frame[1], frame[2:]
	}
	if !group.offsets[offset] {
		msgID := group.base + uint32(offset)
		lp.warnDropped(fmt.Sprintf("s2c_msg_%08x_%d", crc, msgID), "blocked disallowed S->C JAM message 0x%08X/%d (%d bytes)", crc, msgID, len(body))
		return false
	}

	// Deep payload validation for sensitive allowed messages.
	switch crc {
	case jamgroups.Data:
		if offset == 0 { // 38300
			if !lp.validate38300(body) {
				lp.warnDropped("s2c_38300", "blocked disallowed S->C 38300 integrity command (%d bytes)", len(body))
				return false
			}
		}
	case jamgroups.Handoff:
		if offset == 0 { // 20600
			if !lp.validate20600(body) {
				lp.warnDropped("s2c_20600", "blocked S->C 20600 handoff to unauthorized endpoint")
				return false
			}
		}
	case jamgroups.Replays:
		if offset == 4 { // 51804
			if !lp.validate51804(body) {
				lp.warnDropped("s2c_51804", "blocked S->C 51804 replay root outside allowed origin")
				return false
			}
		}
	case jamgroups.Voice:
		if offset == 0 { // 51500
			if !lp.validate51500(body) {
				lp.warnDropped("s2c_51500", "blocked S->C 51500 voice login credentials outside allowed voice policy")
				return false
			}
		} else if offset == 1 { // 51501
			if !lp.validate51501(body) {
				lp.warnDropped("s2c_51501", "blocked S->C 51501 voice channel credentials outside allowed voice policy")
				return false
			}
		}
	case jamgroups.Friends:
		if offset == 14 { // 27114
			if !lp.validate27114(body) {
				lp.warnDropped("s2c_27114", "blocked S->C 27114 ContentHandle outside allowed origin")
				return false
			}
		}
	case jamgroups.Ping:
		if offset == 0 { // 35500
			if len(body) != 12 || binary.LittleEndian.Uint32(body[8:12]) != 0 {
				lp.warnDropped("s2c_35500", "blocked non-empty S->C 35500 ping target list")
				return false
			}
		}
	case jamgroups.Config:
		if offset == 0 { // 36600
			if !validate36600(body) {
				lp.warnDropped("s2c_36600", "blocked S->C 36600 dynamic config with disallowed key/value")
				return false
			}
		}
	case jamgroups.Lobby:
		if offset == 7 { // 20807
			if len(body) < 17 || body[16] != 0 {
				lp.warnDropped("s2c_20807", "blocked S->C 20807 career profile with non-zero blob flags")
				return false
			}
		}
	case jamgroups.Store:
		if offset == 0 { // 26400
			if len(body) != 15 || binary.LittleEndian.Uint32(body[2:6]) != 0 || body[14] != 0 {
				lp.warnDropped("s2c_26400", "blocked non-empty S->C 26400 store catalog")
				return false
			}
		}
	}
	return true
}

func (lp *lobbyProxy) validate38300(body []byte) bool {
	if !lp.policy.IntegrityConsented {
		return false
	}
	if len(body) < 4 {
		return false
	}
	count := uint64(binary.LittleEndian.Uint32(body[:4]))
	if count > 260 || uint64(len(body)) != 4+4*count {
		return false
	}
	scope := lp.policy.IntegrityScope
	if count == 0 {
		return scope.MemoryChecks || scope.FileCompare || scope.Modules || scope.Handles || scope.WindowHashes
	}
	word := func(i uint64) uint32 {
		return binary.LittleEndian.Uint32(body[4+4*i : 8+4*i])
	}
	switch word(0) {
	case 4: // arm memory checks
		return count == 1 && scope.MemoryChecks
	case 1: // handle scan
		return count == 2 && scope.Handles && word(1) <= 1
	case 2: // module-vs-disk compare
		if count < 2 || count > 257 || (!scope.FileCompare && !scope.Modules) {
			return false
		}
		for i := uint64(1); i < count; i++ {
			c := word(i)
			if c == 0 || c >= 0x80 {
				return false
			}
		}
		return true
	case 3: // window rules: MUST be hash-only (flag == 1)
		if !scope.WindowHashes || count < 8 {
			return false
		}
		nRules := uint64(word(1))
		flag := word(2)
		if flag != 1 || nRules < 1 || nRules > 10 || count != 3+5*nRules {
			return false
		}
		for i := uint64(0); i < nRules; i++ {
			l1 := word(3 + 5*i + 1)
			l2 := word(3 + 5*i + 3)
			hits := word(3 + 5*i + 4)
			if l1 > 510 || l2 > 510 || l1%2 != 0 || l2%2 != 0 || hits < 1 || hits > 100 {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func (lp *lobbyProxy) validate20600(body []byte) bool {
	if len(body) != 240 {
		return false
	}
	port := binary.LittleEndian.Uint16(body[45:47])
	if port == 0 {
		return false
	}
	host1, ok1 := fixedCString(body[47:111])
	host2, ok2 := fixedCString(body[111:175])
	if !ok1 || !ok2 || host1 != host2 {
		return false
	}
	ip, err := netip.ParseAddr(host1)
	if err != nil || !ip.Is4() {
		return false
	}
	target := netip.AddrPortFrom(ip.Unmap(), port)
	return slices.Contains(lp.policy.AllowedGameEndpoints, target)
}

func fixedCString(buf []byte) (string, bool) {
	nul := bytes.IndexByte(buf, 0)
	if nul <= 0 {
		return "", false
	}
	for i := nul + 1; i < len(buf); i++ {
		if buf[i] != 0 {
			return "", false
		}
	}
	if !utf8.Valid(buf[:nul]) {
		return "", false
	}
	return string(buf[:nul]), true
}

func readCString(buf []byte, pos int, maxLen int) (string, int, bool) {
	if pos < 0 || pos >= len(buf) {
		return "", 0, false
	}
	nul := bytes.IndexByte(buf[pos:], 0)
	if nul < 0 || nul > maxLen {
		return "", 0, false
	}
	raw := buf[pos : pos+nul]
	if !utf8.Valid(raw) {
		return "", 0, false
	}
	return string(raw), pos + nul + 1, true
}

func hasASCIIControl(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7F {
			return true
		}
	}
	return false
}

func (lp *lobbyProxy) validateReplayURL(raw string, requirePresenceSuffix bool) bool {
	if lp.policy.ReplayRoot == "" || hasASCIIControl(raw) || strings.ContainsAny(raw, `\%#`) {
		return false
	}
	wantU, wantPort, err := replays.ParseRoot(lp.policy.ReplayRoot)
	if err != nil {
		return false
	}
	var gotU *url.URL
	var gotPort int
	if requirePresenceSuffix {
		gotU, err = url.Parse(raw)
		if err != nil || (gotU.Scheme != "http" && gotU.Scheme != "https") || gotU.Hostname() == "" || gotU.User != nil ||
			gotU.ForceQuery || gotU.RawQuery != "" || strings.Contains(raw, "#") {
			return false
		}
		gotPort = 80
		if gotU.Scheme == "https" {
			gotPort = 443
		}
		if p := gotU.Port(); p != "" || strings.HasSuffix(gotU.Host, ":") {
			gotPort, err = strconv.Atoi(p)
			if err != nil || gotPort < 1 || gotPort > 65535 {
				return false
			}
		}
	} else {
		gotU, gotPort, err = replays.ParseRoot(raw)
		if err != nil {
			return false
		}
	}
	if !strings.EqualFold(gotU.Scheme, wantU.Scheme) || !strings.EqualFold(gotU.Hostname(), wantU.Hostname()) || gotPort != wantPort {
		return false
	}
	if strings.Contains(gotU.Path, "..") || gotU.EscapedPath() != gotU.Path {
		return false
	}
	if requirePresenceSuffix {
		prefix := strings.TrimRight(wantU.Path, "/") + "/presence/"
		if !strings.HasPrefix(gotU.Path, prefix) {
			return false
		}
		locale := gotU.Path[len(prefix):]
		if len(locale) != 4 {
			return false
		}
		for i := 0; i < 4; i++ {
			c := locale[i]
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
				return false
			}
		}
		return true
	}
	wantPrefix := strings.TrimRight(wantU.Path, "/")
	if wantPrefix == "" {
		return true
	}
	return gotU.Path == wantPrefix || strings.HasPrefix(gotU.Path, wantPrefix+"/")
}

func (lp *lobbyProxy) validate51804(body []byte) bool {
	if len(body) < 4 {
		return false
	}
	regions := binary.LittleEndian.Uint32(body[:4])
	if regions > 32 {
		return false
	}
	pos := 4
	for range regions {
		if pos+8 > len(body) {
			return false
		}
		pos += 4 // regionID
		roots := binary.LittleEndian.Uint32(body[pos : pos+4])
		pos += 4
		if roots > 32 {
			return false
		}
		for range roots {
			if pos+4 > len(body) {
				return false
			}
			pos += 4 // rootID
			rawURL, next, ok := readCString(body, pos, 512)
			if !ok {
				return false
			}
			pos = next
			if rawURL != "" && !lp.validateReplayURL(rawURL, false) {
				return false
			}
		}
	}
	return pos == len(body)
}

func (lp *lobbyProxy) validateVoiceServerURL(raw string) bool {
	if !lp.policy.Voice.Enabled || len(raw) == 0 || len(raw) > 256 || hasASCIIControl(raw) || strings.Contains(raw, "#") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || strings.HasSuffix(u.Host, ":") {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return false
	}
	if lp.policy.Voice.Builtin {
		if u.Scheme != "http" {
			return false
		}
		p := 80
		if u.Port() != "" {
			var pErr error
			p, pErr = strconv.Atoi(u.Port())
			if pErr != nil {
				return false
			}
		}
		if p != lp.policy.Voice.HTTPPort {
			return false
		}
		if u.Path != "/api2" && u.Path != "/api2/" {
			return false
		}
		if lp.policy.Voice.BuiltinAddr.IsValid() && host == lp.policy.Voice.BuiltinAddr.String() {
			return true
		}
		return lp.policy.Voice.PublicHost != "" && host == strings.ToLower(strings.TrimSuffix(lp.policy.Voice.PublicHost, "."))
	}
	// Vivox provider
	if u.Scheme != "https" || blockedRemoteVoiceDomain(host) {
		return false
	}
	if u.Path != "/api2" && u.Path != "/api2/" {
		return false
	}
	port := 443
	if u.Port() != "" {
		p, err := strconv.Atoi(u.Port())
		if err != nil {
			return false
		}
		port = p
	}
	wantPort := lp.policy.Voice.VivoxPort
	if wantPort == 0 {
		wantPort = 443
	}
	if port != wantPort {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		uip := ip.Unmap()
		if !publicIPv4(uip) || thisPC(uip) {
			return false
		}
	}
	for _, allowed := range lp.policy.Voice.VivoxNames {
		if strings.EqualFold(strings.TrimSuffix(allowed, "."), host) {
			return true
		}
	}
	return false
}

func validSIPChannelURI(s string) bool {
	if len(s) < 6 || len(s) > 256 || !strings.HasPrefix(s, "sip:") {
		return false
	}
	rest := s[4:]
	at := strings.IndexByte(rest, '@')
	if at <= 0 || at >= len(rest)-1 || strings.IndexByte(rest[at+1:], '@') >= 0 {
		return false
	}
	user, domain := rest[:at], rest[at+1:]
	for i := 0; i < len(user); i++ {
		c := user[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			strings.IndexByte("-_.!~()%=+", c) >= 0
		if !ok {
			return false
		}
	}
	if !launcher.ValidHostName(domain) || blockedRemoteVoiceDomain(domain) {
		return false
	}
	if ip, err := netip.ParseAddr(domain); err == nil {
		uip := ip.Unmap()
		if !publicIPv4(uip) || thisPC(uip) {
			return false
		}
	}
	return true
}

func (lp *lobbyProxy) validate51500(body []byte) bool {
	if !lp.policy.Voice.Enabled || len(body) < 27 {
		return false
	}
	pos := 24
	playerName, pos, ok1 := readCString(body, pos, 128) // playerName
	if !ok1 || hasASCIIControl(playerName) {
		return false
	}
	loginToken, pos, ok2 := readCString(body, pos, 2048) // loginToken
	if !ok2 || hasASCIIControl(loginToken) {
		return false
	}
	serverURL, pos, ok3 := readCString(body, pos, 256) // serverURL (+0x90.+0x50)
	if !ok3 || pos != len(body) {
		return false
	}
	return lp.validateVoiceServerURL(serverURL)
}

func (lp *lobbyProxy) validate51501(body []byte) bool {
	if !lp.policy.Voice.Enabled || len(body) < 12 {
		return false
	}
	pos := 8
	channelName, pos, ok1 := readCString(body, pos, 128) // channelName
	if !ok1 || hasASCIIControl(channelName) {
		return false
	}
	serverURL, pos, ok2 := readCString(body, pos, 256) // serverURL (+0xA8.+0x0)
	if !ok2 {
		return false
	}
	joinToken, pos, ok3 := readCString(body, pos, 2048) // joinToken
	if !ok3 || hasASCIIControl(joinToken) {
		return false
	}
	channelURI, pos, ok4 := readCString(body, pos, 256) // channelURI (+0xA8.+0x50)
	if !ok4 || pos != len(body) {
		return false
	}
	return lp.validateVoiceServerURL(serverURL) && validSIPChannelURI(channelURI)
}

func (lp *lobbyProxy) validate27114(body []byte) bool {
	if len(body) < 16 {
		return false
	}
	blobLen := uint64(binary.LittleEndian.Uint32(body[12:16]))
	if blobLen > 2048 || uint64(len(body)) != 16+blobLen {
		return false
	}
	blob := body[16:]
	if len(blob) == 0 {
		return true
	}
	// Strict protobuf parse of bgs.protocol.ContentHandle (fields 1=fixed32, 2=fixed32, 3=bytes[32], 4=string proto_url).
	// Duplicate fields are forbidden and non-empty blobs must carry a non-empty proto_url so the client never falls back
	// to its built-in retail CDN template.
	var (
		seen     uint8
		protoURL string
	)
	pos := 0
	for pos < len(blob) {
		tag, n := binary.Uvarint(blob[pos:])
		if n <= 0 {
			return false
		}
		pos += n
		fieldNum := tag >> 3
		wireType := tag & 7
		if fieldNum < 1 || fieldNum > 4 {
			return false
		}
		bit := uint8(1 << fieldNum)
		if seen&bit != 0 {
			return false
		}
		seen |= bit
		switch fieldNum {
		case 1, 2:
			if wireType != 5 || pos+4 > len(blob) {
				return false
			}
			pos += 4
		case 3:
			if wireType != 2 {
				return false
			}
			l, m := binary.Uvarint(blob[pos:])
			if m <= 0 || l != 32 || uint64(len(blob)-pos-m) < l {
				return false
			}
			pos += m + int(l)
		case 4:
			if wireType != 2 {
				return false
			}
			l, m := binary.Uvarint(blob[pos:])
			if m <= 0 || l > 512 || uint64(len(blob)-pos-m) < l {
				return false
			}
			raw := blob[pos+m : pos+m+int(l)]
			if !utf8.Valid(raw) || bytes.ContainsRune(raw, 0) {
				return false
			}
			protoURL = string(raw)
			pos += m + int(l)
		}
	}
	if protoURL == "" {
		return false
	}
	return lp.validateReplayURL(protoURL, true)
}

func validate36600(body []byte) bool {
	if len(body) < 4 {
		return false
	}
	count := binary.LittleEndian.Uint32(body[:4])
	if count > 8 {
		return false
	}
	pos := 4
	for range count {
		if pos+4 > len(body) {
			return false
		}
		key := binary.LittleEndian.Uint32(body[pos : pos+4])
		pos += 4
		val, next, ok := readCString(body, pos, 64)
		if !ok {
			return false
		}
		pos = next
		switch key {
		case configKeySubtitles:
			if val != "true" && val != "false" {
				return false
			}
		case configKeyMenuHero:
			if len(val) != 18 || !strings.HasPrefix(val, "0x") {
				return false
			}
			for i := 2; i < 18; i++ {
				c := val[i]
				if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
					return false
				}
			}
		default:
			return false
		}
	}
	return pos == len(body)
}
