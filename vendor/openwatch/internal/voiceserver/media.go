// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package voiceserver

// Media: the SDP answer for the library's <invite xmlns='urn:vivox:muc'> and a UDP relay.
//
// What the library offers (vivoxsdk 5.18, VivoxStro::StroRtp::SendVivoxAddChan in its strings):
//
//	v=0 / o=vivox 0 0 IN IP4 10.0.0.11 / c=IN IP4 10.0.0.11 / t=0 0 / m=audio <port> RTP/AVP <pt>
//	a=rtpmap:<pt> ... / a=fmtp:<pt> ... / a=vx_jc: ver=3;mode=3;sub-types=1,7;codecs=0x.. / a=vx_rtcp:0
//	a=vx_rtpe:1 / a=vx_ext:0x..
//
// The 1.74 game's own offer (2026-11-07): m=audio <port> RTP/AVP 127, a=rtpmap:127 VIVOXVANI/32000, a=fmtp:127
// ver=3;mode=3;sub-types=1,7;codecs=0x26, a=vx_jc:60, a=vx_rtcp:0, a=vx_ext:0x4, invite v='2'. 10.0.0.11 is a
// constant, so the server learns the client's address from its packets (latching); the answer is shaped as Unity's
// Vivox realm answered the same offer (answerSDP). The address it names is the public host's (resolved for each answer
// when it is a name, at most once a minute).
//
// Latching is bound to the player: a call only takes packets from the IP of the XMPP connection that opened it, the
// first frame whose sender id may be the account's fixes the port and the call's ids (its sender, its room and its RTP
// stream's SSRC), and a later frame of all those ids from a new port of that IP moves it (NAT rebinding, logged). The
// sender and room ids reach every member of a room in its rosters, but a client's SSRC reaches only the server (it
// forwards under each listener's own), so another player behind the same address cannot move a call. A latch to any
// source would let one stray UDP packet to a port of the range redirect a player's audio. The one exception is a game
// tunnel (ExitLag), which carries the game's UDP through its own servers and leaves its TCP alone: a call whose own
// address has sent nothing for tunnelAfter is taken from the first other address with a frame the account may send
// (tunnelled), and from that one alone after, until its own address sends a frame, which takes the call back (takeBack).
// A game sends from the start of its call, so only a call that has no voice at all is ever open to it. A player that
// reaches the server through a router's hairpin NAT sends its XMPP and its media from the same address, the router's.
//
// The relay gives each call its own UDP port and does what Unity's Vivox server did with two clients of Unity's
// public Linux voice library (5.28, 2026-11-08): it forwards each sender's voice frames to the others in the room (no
// mixing), tells every member who each voice sender is (roster frames), and keeps each call alive with a keepalive
// frame and a ping every 5 s.
//
// A media frame follows the 12-byte RTP header (pt 127):
//
//	[0:2] 0x6001 from a client, 0x6003 from the server
//	[2:4] size<<6 | type; size = the frame's bytes after [0:2]; type 9 = a sender's frame (voice, or idle with
//	      no voice data), 7 = roster, 1 = server keepalive
//	[4:8] the sender's id (the client's own, constant per account), [8:12] the room's id (the same for every
//	      member), [12:16] the sender's level, [16:20] flags, [20:] voice data
//
// What that server does, and this relay copies:
// - a voice frame reaches the others unchanged except [0:2] = 0x6003 and the flags: 0x4000 cleared, 0x0001 set
// (the game sends 0x4000 on every push-to-talk frame; listeners got 0x0001 = speaking), each under the
// listener's own RTP stream (the server's SSRC, sequence and 32 kHz timestamp). The server holds the frames about
// 160 ms and sends on its own 20 ms clock: each listener gets one packet per 20 ms slot that holds the frame of
// every member who talks in it (the first whole, each next one without its 2-byte marker), and every packet of the
// listener's stream is stamped on that clock's 640 steps. A talker's frames keep the spacing of its own RTP
// timestamps, tied to the slots at the first frame of each spurt (pace). Forwarding each frame at once as its own
// packet passed the talker's network jitter on, and with two talkers gave the listener two packets per slot on two
// timestamp lines: choppy voice that got worse the more people talked (2026-12-04, 2026-12-05). Idle frames go nowhere and
// a sender never gets its own frames back. The sender id must stay the client's own: Unity's library got
// 600 frames under an id the server picked and never showed the talker speaking (2026-11-08), so the clients
// derive it from the account and check it. Each account is bound to the id it uses while it has a call with it
// and for a while after (ids.go), so no player can send under a teammate's id.
// - roster (type 7, flags 0x40): one entry per member {u32 n, 03 20 00 01, room id, sender id, account name
// + NUL, u8 length + "<xmpp resource>.<callid>", u32 codecs 0x26}, n = the bytes after the room and sender
// ids. A member whose first frame arrives gets the whole room, the others get its entry; a leaver's entry is
// sent as {u32 n, 01 00 00 02, room id, sender id, name + NUL, u8 length + tag}. Each roster goes 3 times,
// 20 ms apart. Without it the game plays the others' voice but never knows who talks: no speaking names.
// - keepalive (type 1, all ids 0, flags 0x0120) and a ping (RTP pt 126, "lmpp" + unix seconds + microseconds
// + a counter) every 5 s; the client answers a ping with the same packet and the marker bit set, and its
// own pings are answered the same way.

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openwatch/internal/logx"
	"openwatch/internal/tasks"
)

// answerSDP is the answer to an offer, shaped as Unity's Vivox realm answered the 1.74 game's own offer on
// 2026-11-07:
//
//	v=0 / o=- <id> <id> IN IP4 <ip> / s=session / c=IN IP4 <ip> / t=0 0 / m=audio <port> RTP/AVP <offer's types>
//	the offer's a=rtpmap and a=fmtp lines / a=candidate <n> 1 pas<n> UDP 1.0 <ip> <port> / a=vx_chan_type:static /
//	a=vx_rtcp:<offer's, 0 when absent>
//
// The offer's a=vx_jc and a=vx_ext are not sent back (Unity does not). An offer's a=vx_rtpe is answered with 0: the
// relay forwards the frames as they come and takes no RTP encryption. id is the session and candidate number.
func answerSDP(offer, ip string, port int, id uint32) (string, error) {
	nl := "\n"
	if strings.Contains(offer, "\r\n") {
		nl = "\r\n"
	}
	var media, codecs []string
	rtcp, rtpe := "0", false
	for _, line := range strings.Split(strings.ReplaceAll(offer, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "m=audio "):
			f := strings.Fields(line)
			if len(f) < 4 {
				return "", fmt.Errorf("bad m= line %q", line)
			}
			f[1] = strconv.Itoa(port)
			media = f
		case strings.HasPrefix(line, "a=rtpmap:"), strings.HasPrefix(line, "a=fmtp:"):
			codecs = append(codecs, line)
		case strings.HasPrefix(line, "a=vx_rtcp:"):
			rtcp = strings.TrimPrefix(line, "a=vx_rtcp:")
		case strings.HasPrefix(line, "a=vx_rtpe:"):
			rtpe = true
		}
	}
	if media == nil {
		return "", errors.New("no m=audio line")
	}
	n := strconv.FormatUint(uint64(id), 10)
	out := []string{"v=0", "o=- " + n + " " + n + " IN IP4 " + ip, "s=session", "c=IN IP4 " + ip, "t=0 0",
		strings.Join(media, " ")}
	out = append(out, codecs...)
	out = append(out, "a=candidate "+n+" 1 pas"+n+" UDP 1.0 "+ip+" "+strconv.Itoa(port), "a=vx_chan_type:static",
		"a=vx_rtcp:"+rtcp)
	if rtpe {
		out = append(out, "a=vx_rtpe:0")
	}
	return strings.Join(out, nl) + nl, nil
}

type mediaServer struct {
	ip   string // the address put in answers without host, and its fallback
	host string // the public host name: resolved for each answer, "" for none
	bind string // the address the UDP ports listen on
	// rosterRepeat, rosterGap, tickEvery and lostAfter are the real server's 3 x 20 ms, 5 s and lostRTP; tests shorten them.
	rosterRepeat int
	rosterGap    time.Duration
	tickEvery    time.Duration
	lostAfter    time.Duration
	hold         int64 // slots a voice frame waits before it is sent (pace)
	lo, hi       int
	log          logx.Logger
	warnings     logx.Limiter // the lines a peer can repeat
	now          func() time.Time

	// tunnelAfter is how long a call waits for its player's own address before another may bring its frames (tunnelled).
	tunnelAfter time.Duration

	// lost takes a call whose game sent nothing for lostAfter out of its room (xmppServer.lostCall); nil: the call ends.
	lost func(*leg)

	hmu    sync.Mutex
	hostIP string    // host's last address
	hostAt time.Time // when it was resolved

	mu    sync.Mutex
	legs  map[int]*leg          // by port
	rooms map[string]*mediaRoom // the calls of each room whose ids are known

	ids   *senderIDs // each account's sender id (ids.go), under mu
	perIP int        // calls of one address at once

	vouched sync.Map // netip.AddrPort -> netip.Addr: a relay's socket and the address its datagrams are taken as (Server.Vouch)
}

// from reports whether a datagram from src is from the address want: src's own, or the one a relay vouched for it as.
func (m *mediaServer) from(src netip.AddrPort, want netip.Addr) bool {
	if src.Addr() == want {
		return true
	}
	v, ok := m.vouched.Load(src)
	return ok && v.(netip.Addr) == want
}

func newMediaServer(cfg settings, log logx.Logger) *mediaServer {
	return &mediaServer{ip: cfg.mediaIP, host: cfg.mediaHost, bind: cfg.mediaBind, rosterRepeat: 3,
		rosterGap: 20 * time.Millisecond, tickEvery: 5 * time.Second, lostAfter: lostRTP, tunnelAfter: tunnelWait, hold: voiceHold, lo: cfg.mediaPorts[0], hi: cfg.mediaPorts[1],
		log: log, now: time.Now, legs: map[int]*leg{}, rooms: map[string]*mediaRoom{}, ids: newSenderIDs(), perIP: cfg.callsPerIP}
}

// mediaRoom holds a room's calls whose ids are known, in the order they opened: a list replaced whole when one comes or
// goes (under mediaServer.mu), read with one atomic load. A voice frame is queued under mu (take) and the pacer sends
// each slot under it (pace).
type mediaRoom struct {
	members atomic.Pointer[[]*leg]
	log     logx.Logger

	// The voice on its way out (pace), under mu: the 20 ms slots from epoch, the last slot sent, each talker's frames.
	mu     sync.Mutex
	epoch  time.Time
	hold   int64
	sent   int64
	pacing bool
	talk   map[*leg]*talker
	ride   map[*leg][]riding // roster frames each member is still to get, in its next slots
}

// packetMost is the most bytes of frames one packet to a call may have: a datagram below an Ethernet MTU (1472 bytes of
// UDP payload), so that it is never cut in two on its way. A game's voice frame is 91 to 151 bytes (2026-12-05), so a
// packet holds about 10 talkers of a slot; a frame past that is left out and counted (leg.overflow): 10 talking at once
// in one room of 11 or more, a match's.
const packetMost = 1400

// rideWaitMost is how many slots a repeat of a roster frame waits for room behind the voice before it keeps its room
// ahead of the voice: a copy sent as a packet of its own would take a sequence number, 20 ms of everyone's voice.
const rideWaitMost = 10

// riding is a roster frame on its way to a member: it goes in left more slots; sent is how many copies went, waited how
// many slots its next copy found no room. A frame's first copy (sent 0) keeps its room in the next slot, ahead of the
// voice: until it lands the member drops the voice of whoever it names (a split roster's later frames too).
type riding struct {
	f      []byte
	left   int
	sent   int
	waited int
}

// due is whether the copy keeps its room in the slot ahead of the voice: a first copy, or a repeat that waited long (one
// a slot).
func (g *riding) due() bool { return g.sent == 0 || g.waited >= rideWaitMost }

// setMembersLocked makes the room's list again from the calls (under mu).
func (m *mediaServer) setMembersLocked(room string) {
	var list []*leg
	for _, o := range m.legs {
		if o.room == room && o.known.Load() {
			list = append(list, o)
		}
	}
	if len(list) == 0 {
		delete(m.rooms, room)
		return
	}
	sort.Slice(list, func(i, j int) bool { return list[i].opened.Before(list[j].opened) })
	r := m.rooms[room]
	if r == nil {
		r = &mediaRoom{log: m.log, epoch: time.Now(), hold: m.hold, talk: map[*leg]*talker{}}
		m.rooms[room] = r
	}
	r.members.Store(&list)
	for _, o := range list {
		o.inRoom.Store(r)
	}
}

// warn logs a line a peer can repeat: the first and then at each power of two, counted by key.
func (m *mediaServer) warn(key, format string, args ...any) {
	if n := m.warnings.Hit(key); n != 0 {
		m.log.Warnf("[voice] "+format+" (%d so far)", append(args, n)...)
	}
}

// closeAll ends every call (a server that stops).
func (m *mediaServer) closeAll() {
	m.mu.Lock()
	legs := make([]*leg, 0, len(m.legs))
	for _, l := range m.legs {
		legs = append(legs, l)
	}
	m.mu.Unlock()
	for _, l := range legs {
		l.close("the server stopped")
	}
}

const (
	// mediaHostTTL is how long a resolved public host is used before it is resolved again.
	mediaHostTTL = 60 * time.Second
	// mediaHostTimeout bounds one lookup (it holds up an invite answer).
	mediaHostTimeout = 3 * time.Second
)

// answerIP is the address an SDP answer names: the public host's IPv4, resolved at most once per mediaHostTTL, when it
// is a name; its address when it is one, or when the lookup fails (logged, and tried again on the next answer).
func (m *mediaServer) answerIP() string {
	if m.host == "" {
		return m.ip
	}
	m.hmu.Lock()
	defer m.hmu.Unlock()
	now := m.now()
	if m.hostIP != "" && now.Sub(m.hostAt) < mediaHostTTL {
		return m.hostIP
	}
	ctx, cancel := context.WithTimeout(context.Background(), mediaHostTimeout)
	defer cancel()
	ips, err := lookupIPv4(ctx, m.host)
	ip := ""
	for _, a := range ips {
		if v4 := a.To4(); v4 != nil {
			ip = v4.String()
			break
		}
	}
	if ip == "" {
		if err == nil {
			err = errors.New("no IPv4 address")
		}
		m.log.Warnf("[voice] The public host %s does not resolve (%v): the calls are answered with %s", m.host, err, m.ip)
		return m.ip
	}
	if ip != m.hostIP && m.hostIP != "" {
		m.log.Infof("[voice] The public host %s is at %s now (was %s)", m.host, ip, m.hostIP)
	}
	m.hostIP, m.hostAt = ip, now
	return ip
}

// leg is one client's call: its port here and the address its packets come from.
type leg struct {
	srv          *mediaServer
	callid, room string
	user         string // the account node, ".<issuer>.<user>.": the roster's name
	resource     string // the XMPP resource of the connection that opened the call: the roster's tag
	port         int
	conn         *net.UDPConn
	want         netip.Addr // the IP of the XMPP connection that opened the call: the only source taken, but for tunnel
	own          bool       // a packet came from want (the receive loop's alone)
	other        netip.Addr // the first other address that sent to the port (the receive loop's alone)
	crowd        bool       // more than one other address did (the receive loop's alone)
	tunnel       netip.Addr // the address of the game tunnel that brings the call's packets (tunnelled; the receive loop's alone)
	peer         atomic.Pointer[netip.AddrPort]
	in, out      atomic.Uint64
	last         atomic.Int64  // when the last packet of its game came (unix ns)
	quiet        atomic.Int64  // the longest time its game sent nothing, from the call's start (ns)
	dropped      atomic.Uint64 // packets from another IP
	moves        atomic.Uint64 // peer changes after the first latch
	opened       time.Time
	once         sync.Once
	stop         chan struct{} // closed by close: ends the 5 s ticker

	// The call's ids, from its first frame (frame header above); known is set once they are.
	known           atomic.Bool
	sender, channel atomic.Uint32             // the others' loops read them for a roster; a call taken back (takeBack) changes them
	csrc            uint32                    // the client's RTP stream's SSRC (the receive loop's alone)
	inRoom          atomic.Pointer[mediaRoom] // its room's calls, once its ids are known

	// The server's RTP stream to this call: one SSRC, sequence and timestamp clock for every frame and ping sent.
	wmu       sync.Mutex
	ssrc      uint32
	seq       uint16
	obuf      [rtpHead + maxDatagram]byte // the packet being sent, under wmu
	forwarded atomic.Uint64               // voice frames sent to this call from the others
	overflow  atomic.Uint64               // voice frames left out of a full packet to this call (packetMost)
	heard     atomic.Int64                // when voice was last sent to this call (unix ns): no keepalive then
	refused   atomic.Uint64               // frames dropped for their ids (claim)

	// The arrival jitter of this call's voice frames against their own timestamps (RFC 3550 6.4.1), kept by the receive
	// loop alone and read when the call ends: in 1/32 ms, and the largest single step.
	transit            int64
	jitterSeen         bool
	jitter, jitterMost atomic.Int64
}

// spurtGap is how long a talker may send no voice before its next frame is tied to the slots again (pace).
const spurtGap = time.Second

// voiceSlot is the relay's clock step: one frame of a talker, 20 ms (640 of the 32 kHz timestamps). voiceHold is how many
// slots a frame waits before it goes out: Unity's server sent each frame 155 to 174 ms after it came (2026-12-05), which
// takes up a talker's network jitter so the listener gets an even stream. talkQueue is how many slots ahead a talker's
// frames can wait.
const (
	voiceSlot   = 20 * time.Millisecond
	slotStamp   = 640
	voiceHold   = 8
	talkQueue   = 64
	idleSlotsUp = 50 // the pacer stops after a second with nothing to send
)

// Frame constants (header above).
const (
	frameFromClient = 0x6001
	frameFromServer = 0x6003
	frameSender     = 9
	frameRoster     = 7
	frameKeepalive  = 1
	frameHead       = 20 // the frame header: marker, size|type, sender, room, level, flags
	rtpHead         = 12
	ptVoice         = 127
	ptPing          = 126
	flagSpeaking    = 0x0001
	flagUnvoiced    = 0x4000
	flagRoster      = 0x40
	flagKeepalive   = 0x0120
	rosterCodecs    = 0x26 // the codecs mask of the game's offer (codecs=0x26) and of Unity's roster
)

// frameOf is the frame of a client packet (RTP pt 127 carrying a 0x6001 type 9 frame), or nil.
func frameOf(pkt []byte) []byte {
	if len(pkt) < rtpHead+frameHead || pkt[0]>>6 != 2 || pkt[1]&0x7f != ptVoice {
		return nil
	}
	f := pkt[rtpHead:]
	if binary.BigEndian.Uint16(f) != frameFromClient || binary.BigEndian.Uint16(f[2:])&0x3f != frameSender {
		return nil
	}
	return f
}

// markForwarded makes a client's voice frame, in place, as the server sends it on: 0x6003, flags 0x4000 cleared and
// 0x0001 set.
func markForwarded(f []byte) {
	binary.BigEndian.PutUint16(f, frameFromServer)
	flags := binary.BigEndian.Uint32(f[16:])
	binary.BigEndian.PutUint32(f[16:], flags&^flagUnvoiced|flagSpeaking)
}

// serverFrame is a frame from the server of type typ with all ids 0 and body after the 20-byte header.
func serverFrame(typ uint16, flags uint32, body []byte) []byte {
	f := make([]byte, frameHead, frameHead+len(body))
	binary.BigEndian.PutUint16(f, frameFromServer)
	binary.BigEndian.PutUint32(f[16:], flags)
	f = append(f, body...)
	binary.BigEndian.PutUint16(f[2:], uint16(len(f)-2)<<6|typ)
	return f
}

// rosterTag is a member's tag in a roster: "<xmpp resource>.<callid>", at most 255 bytes.
func rosterTag(l *leg) string {
	tag := l.resource + "." + l.callid
	if len(tag) > 255 {
		tag = tag[:255]
	}
	return tag
}

// rosterEntrySize is the bytes of member l's entry in a roster frame.
func rosterEntrySize(l *leg, add bool) int {
	n := 16 + len(l.user) + 2 + len(rosterTag(l))
	if add {
		n += 4
	}
	return n
}

// appendRosterEntry appends member l's entry in a roster frame (header above); add is false for a leaver.
func appendRosterEntry(e []byte, l *leg, add bool) []byte {
	tag := rosterTag(l)
	op := [4]byte{0x01, 0x00, 0x00, 0x02}
	if add {
		op = [4]byte{0x03, 0x20, 0x00, 0x01}
	}
	e = binary.BigEndian.AppendUint32(e, uint32(rosterEntrySize(l, add)-16))
	e = append(e, op[:]...)
	e = binary.BigEndian.AppendUint32(e, l.channel.Load())
	e = binary.BigEndian.AppendUint32(e, l.sender.Load())
	e = append(e, l.user...)
	e = append(e, 0, byte(len(tag)))
	e = append(e, tag...)
	if add {
		e = binary.BigEndian.AppendUint32(e, rosterCodecs)
	}
	return e
}

// rosterMost is the most bytes a roster frame may have: its size, after the marker, has 10 bits.
const rosterMost = 1023 + 2

// rosterFrames is a roster of members (add) or of leavers (!add) in as many frames as it takes, each at most rosterMost:
// one frame of a room of more than about 10 members of the game's name lengths would wrap its size, and its joiner would
// read nobody (2026-12-05). Each entry carries its own add or leave, so the client takes the frames one by one, as it
// takes a join's or a leave's frame of one entry.
func rosterFrames(members []*leg, add bool) [][]byte {
	var out [][]byte
	for len(members) > 0 {
		k, size := 1, frameHead+rosterEntrySize(members[0], add)
		for k < len(members) && size+rosterEntrySize(members[k], add) <= rosterMost {
			size += rosterEntrySize(members[k], add)
			k++
		}
		out = append(out, rosterFrame(members[:k], add))
		members = members[k:]
	}
	return out
}

// rosterFrame is a roster of members (add) or of leavers (!add) in one frame, made in one buffer of its size; it must fit
// rosterMost (rosterFrames).
func rosterFrame(members []*leg, add bool) []byte {
	size := frameHead
	for _, m := range members {
		size += rosterEntrySize(m, add)
	}
	f := make([]byte, frameHead, size)
	binary.BigEndian.PutUint16(f, frameFromServer)
	binary.BigEndian.PutUint32(f[16:], flagRoster)
	for _, m := range members {
		f = appendRosterEntry(f, m, add)
	}
	binary.BigEndian.PutUint16(f[2:], uint16(len(f)-2)<<6|frameRoster)
	return f
}

// send writes a frame (or, for ptPing, a ping payload) to the call under the server's RTP stream, stamped with the call's
// clock now.
func (l *leg) send(pt byte, payload []byte) bool {
	to := l.peer.Load()
	if to == nil || len(payload) > maxDatagram {
		return false
	}
	l.wmu.Lock()
	defer l.wmu.Unlock()
	p := append(l.obuf[:rtpHead], payload...)
	return l.writeLocked(pt, p, l.clock(time.Now()), *to) == nil
}

// clock is the call's RTP clock at t: 32 kHz from its opening, in steps of a slot, as Unity's server stamps every packet.
func (l *leg) clock(t time.Time) uint32 {
	if t.Before(l.opened) {
		return 0
	}
	return uint32(t.Sub(l.opened)/voiceSlot) * slotStamp
}

// writeLocked sends p, a packet in obuf whose payload follows the RTP header, under the call's stream with timestamp
// stamp; wmu is held. A ping keeps the last packet's sequence number, as Unity's server sends it: the client's jitter
// buffer counts every new number as 20 ms of voice.
func (l *leg) writeLocked(pt byte, p []byte, stamp uint32, to netip.AddrPort) error {
	if pt != ptPing {
		l.seq++
	}
	p[0], p[1] = 0x80, pt
	binary.BigEndian.PutUint16(p[2:], l.seq)
	binary.BigEndian.PutUint32(p[4:], stamp)
	binary.BigEndian.PutUint32(p[8:], l.ssrc)
	_, err := l.conn.WriteToUDPAddrPort(p, to)
	if err == nil {
		l.out.Add(1)
	}
	return err
}

// talker is a member's voice on its way out: its frames by slot, and the tie of its RTP timestamps to the room's slots
// (the spurt's first frame at ts0 goes in slot0).
type talker struct {
	ts0         uint32
	slot0, last int64
	at          time.Time // when its last frame came
	q           [talkQueue]queued
}

// queued is a frame waiting for its slot while on; f keeps its buffer for the next.
type queued struct {
	slot int64
	on   bool
	f    []byte
}

// slotAt is the room's slot at t.
func (r *mediaRoom) slotAt(t time.Time) int64 { return int64(t.Sub(r.epoch) / voiceSlot) }

// take queues the voice frame f of talker l, its RTP timestamp ts, which came at at. Its slot keeps the spacing of the
// talker's timestamps from the spurt's first frame, which waits hold slots. A spurt starts again after a pause
// (spurtGap), a frame whose slot has gone (later than the hold allows), or one too far ahead (a new clock). A frame
// whose slot is taken (a timestamp that does not move) goes in the slot after the last; one out of order whose slot is
// still free goes in its own.
func (r *mediaRoom) take(l *leg, f []byte, ts uint32, at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t := r.talk[l]
	if t == nil {
		t = &talker{}
		r.talk[l] = t
	}
	now := r.slotAt(at)
	if !r.pacing { // the slots went by unsent while nobody talked
		r.sent = max(r.sent, now-1)
	}
	slot := t.slot0 + (int64(int32(ts-t.ts0))+slotStamp/2)/slotStamp
	if t.at.IsZero() || at.Sub(t.at) > spurtGap || slot <= r.sent || slot >= now+talkQueue {
		t.ts0, t.slot0 = ts, max(now+r.hold, t.last+1)
		slot = t.slot0
	} else if q := &t.q[slot%talkQueue]; q.on && q.slot == slot {
		slot = t.last + 1
	}
	if slot >= now+talkQueue { // a talker that sends faster than its slots: the queue is full
		return
	}
	q := &t.q[slot%talkQueue]
	q.slot, q.on, q.f = slot, true, append(q.f[:0], f...)
	t.last, t.at = max(t.last, slot), at
	if !r.pacing {
		r.pacing = true
		go r.pace()
	}
}

// pace sends the room's queued voice, slot by slot, until a second goes by with none.
func (r *mediaRoom) pace() {
	tick := time.NewTicker(voiceSlot)
	defer tick.Stop()
	idle := 0
	for range tick.C {
		more := false
		if tasks.Contain(r.log, "a voice room's sender", func() { more = r.paceSlot(&idle) }) {
			r.restart()
			return
		}
		if !more {
			return
		}
	}
}

// paceSlot sends the slots that are due; false when the pacer is to end.
func (r *mediaRoom) paceSlot(idle *int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now, any := r.slotAt(time.Now()), false
	for s := r.sent + 1; s <= now; s++ {
		any = r.sendLocked(s) || any
	}
	r.sent = max(r.sent, now)
	if any {
		*idle = 0
	} else if *idle++; *idle >= idleSlotsUp && !r.queuedLocked() {
		r.pacing = false
		return false
	}
	return true
}

// restart drops the voice that waited when the pacer panicked, which would panic again: the next frame starts a new pacer. The
// roster frames that waited go without it, or a player who had just joined would not hear the others.
func (r *mediaRoom) restart() {
	r.mu.Lock()
	defer r.mu.Unlock()
	clear(r.talk)
	for l, rides := range r.ride {
		frames := make([][]byte, len(rides))
		for i, x := range rides {
			frames[i] = x.f
		}
		l.repeat(frames...)
	}
	clear(r.ride)
	r.pacing = false
}

// queuedLocked reports whether any frame waits for its slot.
func (r *mediaRoom) queuedLocked() bool {
	for _, t := range r.talk {
		if t.last > r.sent {
			return true
		}
	}
	return len(r.ride) > 0
}

// sendLocked sends slot s: each member one packet with the frames of the others due in it, in the members' order, the
// first whole and each next one without its marker (as Unity's server packs them), stamped with the slot's time on the
// member's clock; the frames are then let go. False when no frame was due.
func (r *mediaRoom) sendLocked(s int64) bool {
	members := *r.members.Load()
	due := len(r.ride) > 0
	for _, m := range members {
		if t := r.talk[m]; t != nil && t.q[s%talkQueue].on && t.q[s%talkQueue].slot == s {
			due = true
			break
		}
	}
	if !due {
		return false
	}
	at := r.epoch.Add(time.Duration(s) * voiceSlot)
	for _, o := range members {
		rides := r.ride[o]
		to := o.peer.Load()
		if to == nil { // a call with no address yet: its copies are spent unsent
			for i := range rides {
				rides[i].left--
			}
			continue
		}
		r.sendTo(o, *to, members, rides, s, at)
	}
	in := make(map[*leg]bool, len(members))
	for _, m := range members {
		in[m] = true
	}
	for o, rides := range r.ride { // a copy that did not fit its slot waits for the next; one of a call gone is dropped
		if !in[o] {
			delete(r.ride, o)
			continue
		}
		kept := rides[:0]
		for _, g := range rides {
			if g.left > 0 {
				kept = append(kept, g)
			}
		}
		if len(kept) == 0 {
			delete(r.ride, o)
		} else {
			r.ride[o] = kept
		}
	}
	for _, m := range members {
		if t := r.talk[m]; t != nil && t.q[s%talkQueue].slot == s {
			t.q[s%talkQueue].on = false
		}
	}
	return true
}

// sendTo sends member o, at address to, its packet of slot s: the due voice of the others, and what of its roster copies fits.
func (r *mediaRoom) sendTo(o *leg, to netip.AddrPort, members []*leg, rides []riding, s int64, at time.Time) {
	o.wmu.Lock()
	defer o.wmu.Unlock()
	// first copies, then repeats, each in the order it came; the copies due keep their room and the voice takes the
	// rest, so a split roster's frames all land in the slot after the join
	sort.SliceStable(rides, func(i, j int) bool { return rides[i].sent == 0 && rides[j].sent > 0 })
	room, repeat := packetMost, false
	for i := range rides { // all first copies that fit, and one repeat that waited long, so the voice keeps a slot's room
		g := &rides[i]
		if !g.due() || room-len(g.f) < 0 || (g.sent > 0 && repeat) {
			continue
		}
		room -= len(g.f)
		repeat = repeat || g.sent > 0
	}
	p, n := o.obuf[:rtpHead], 0
	for _, m := range members {
		t := r.talk[m]
		if m == o || t == nil || !t.q[s%talkQueue].on || t.q[s%talkQueue].slot != s {
			continue
		}
		f := t.q[s%talkQueue].f
		if n > 0 {
			f = f[2:]
		}
		if len(p)-rtpHead+len(f) > room {
			o.overflow.Add(1)
			continue
		}
		p, n = append(p, f...), n+1
	}
	voice := n
	for i := range rides {
		f := rides[i].f
		if n > 0 {
			f = f[2:]
		}
		if n == 0 || len(p)-rtpHead+len(f) <= packetMost { // alone, a copy goes whatever its size
			p, n = append(p, f...), n+1
			rides[i].left--
			rides[i].sent++
			rides[i].waited = 0
		} else {
			rides[i].waited++
		}
	}
	if n > 0 && o.writeLocked(ptVoice, p, o.clock(at), to) == nil && voice > 0 {
		o.forwarded.Add(uint64(voice))
		o.heard.Store(at.UnixNano())
	}
}

// leave lets a call's queued voice go when it closes.
func (r *mediaRoom) leave(l *leg) {
	r.mu.Lock()
	delete(r.talk, l)
	delete(r.ride, l)
	r.mu.Unlock()
}

// maxDatagram is the most a datagram of a call may hold: the receive buffer's size.
const maxDatagram = 2048

// roster sends a roster frame to the call rosterRepeat times, in its next slots: behind the voice due in a slot, without
// its marker, as Unity's server packs it, and as its own packet in a slot with none. Sent apart from the voice, each copy
// took a sequence number of its own, which the client's jitter buffer plays as 20 ms of silence: a join or leave cut
// three holes into the voice of everyone talking (2026-12-05). A call not in a room yet gets it by repeat.
func (l *leg) roster(frame []byte) {
	r := l.inRoom.Load()
	if r == nil {
		l.repeat(frame)
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	select {
	case <-l.stop: // a call that closed takes no more (its copies went with it, leave)
		return
	default:
	}
	if r.ride == nil {
		r.ride = map[*leg][]riding{}
	}
	r.ride[l] = append(r.ride[l], riding{f: frame, left: l.srv.rosterRepeat})
	if !r.pacing {
		r.sent = max(r.sent, r.slotAt(time.Now())-1)
		r.pacing = true
		go r.pace()
	}
}

// repeat sends the frames to the call, in their order, rosterRepeat times, rosterGap apart (in the background: the caller is a
// receive loop).
func (l *leg) repeat(frames ...[]byte) {
	go tasks.Contain(l.srv.log, "a voice call's roster", func() {
		for i := 0; i < l.srv.rosterRepeat; i++ {
			if i > 0 {
				select {
				case <-l.stop:
					return
				case <-time.After(l.srv.rosterGap):
				}
			}
			for _, frame := range frames {
				l.send(ptVoice, frame)
			}
		}
	})
}

// claim binds a call to the ids of its first frame, or says why not (the frame is then dropped). The sender id is
// the account's own (header above): an id another account holds (ids.go: while it has a call with it, and for idGrace
// after) is refused, and so is another id while the account's own holds, so a player cannot speak under a teammate's
// name; an id nobody holds is free, so an account that took another's id first cannot keep that player out for good.
// 0 is the server's. The room id is the frame's: a wrong one only loses the sender's own audio. Later frames must carry
// the same ids, and the frame's SSRC (run). own: the frame is from the player's own address, which an id that another address brought
// (tunnelled) does not hold up.
func (m *mediaServer) claim(l *leg, sender, channel, ssrc uint32, own bool) string {
	if sender == 0 {
		return "sender id 0"
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if holder := m.ids.holder(sender, now, m.live); holder != "" && holder != l.user {
		return "the sender id of another account"
	}
	if b := m.ids.byUser[l.user]; b != nil && b.id != sender && !(own && b.other) && m.ids.holds(l.user, now, m.live) {
		return "not this account's sender id"
	}
	m.ids.bind(l.user, sender, now, m.live)
	m.ids.byUser[l.user].other = !own
	l.sender.Store(sender)
	l.channel.Store(channel)
	l.csrc = ssrc
	l.known.Store(true)
	m.setMembersLocked(l.room)
	return ""
}

// live reports whether user has a call whose ids are known (under m.mu): its sender id holds while it does.
func (m *mediaServer) live(user string) bool {
	for _, l := range m.legs {
		if l.user == user && l.known.Load() {
			return true
		}
	}
	return false
}

// refuse drops a frame whose ids claim refused or that changed after it (counted, and logged at powers of two).
func (l *leg) refuse(why string, sender uint32) {
	l.refused.Add(1)
	l.srv.warn("ids "+l.user, "%s: voice frames under the sender id %08x dropped: %s", shown(l.user), sender, why)
}

// members are the legs of a room whose ids are known, in the order they opened.
func (m *mediaServer) members(room string) []*leg {
	m.mu.Lock()
	r := m.rooms[room]
	m.mu.Unlock()
	if r == nil {
		return nil
	}
	return *r.members.Load()
}

// announce tells a room that l is in it, once its ids are known: l gets the whole room, the others l's entry.
func (m *mediaServer) announce(l *leg) {
	all := m.members(l.room)
	for _, f := range rosterFrames(all, true) {
		l.roster(f)
	}
	delta := rosterFrame([]*leg{l}, true)
	for _, o := range all {
		if o != l {
			o.roster(delta)
		}
	}
	from := "?"
	if p := l.peer.Load(); p != nil {
		from = p.String()
	}
	m.log.Infof("[voice] %s speaks as %08x in %s (%d in its call), from %s", shown(l.user), l.sender.Load(), shown(l.room), len(all), from)
}

// lostRTP is how long a call's game may send nothing: the prelogin's LostRTPTimeout, which the game waits for the
// server. An idle game still sends a few packets a second (idle frames, ping answers), so a call this quiet is a game
// that is gone without closing its connection (its PC asleep, its network lost, the process hung).
const lostRTP = 30 * time.Second

// ticker sends the call a ping every tickEvery until it closes, and a keepalive frame when it was sent no voice in that
// time: Unity's server sends none to a call that hears voice, and the client plays one in a voice stream as 20 ms of
// silence. A call whose game sent nothing for lostAfter leaves its room, so the others stop counting it.
func (l *leg) ticker() {
	t := time.NewTicker(l.srv.tickEvery)
	defer t.Stop()
	keepalive := serverFrame(frameKeepalive, flagKeepalive, nil)
	ping := append([]byte("lmpp"), make([]byte, 12)...)
	var pings uint32
	for {
		select {
		case <-l.stop:
			return
		case <-t.C:
		}
		now := time.Now()
		if now.Sub(time.Unix(0, l.last.Load())) >= l.srv.lostAfter {
			l.end(fmt.Sprintf("its game sent nothing for %v", l.srv.lostAfter))
			return
		}
		l.keepalive(keepalive)
		pings++
		binary.BigEndian.PutUint32(ping[4:], uint32(now.Unix()))
		binary.BigEndian.PutUint32(ping[8:], uint32(now.Nanosecond()/1000))
		binary.BigEndian.PutUint32(ping[12:], pings)
		l.send(ptPing, ping)
	}
}

// keepalive sends the call the keepalive frame f when it was sent no voice for a tick. The test and the write are under
// wmu, as the pacer's voice is: checked first and written after, a keepalive could go just behind the first voice of a
// spurt and play as 20 ms of silence in it.
func (l *leg) keepalive(f []byte) {
	to := l.peer.Load()
	if to == nil {
		return
	}
	l.wmu.Lock()
	defer l.wmu.Unlock()
	now := time.Now()
	if now.UnixNano()-l.heard.Load() < int64(l.srv.tickEvery) {
		return
	}
	l.writeLocked(ptVoice, append(l.obuf[:rtpHead], f...), l.clock(now), *to)
}

// pingPacket handles an RTP pt 126 packet: the client's own ping is answered with the marker bit set; an answer to
// the server's needs nothing.
func (l *leg) pingPacket(pkt []byte, from netip.AddrPort) {
	if len(pkt) < rtpHead+16 || string(pkt[rtpHead:rtpHead+4]) != "lmpp" || pkt[1]&0x80 != 0 {
		return
	}
	pkt[1] |= 0x80 // answered in place: the packet is the receive buffer's, read again after
	l.conn.WriteToUDPAddrPort(pkt, from)
}

// open gives a call a port and starts relaying it; user and resource are the account node and XMPP resource of the
// connection that asked (the roster names them), from its IP (nil: no packet is taken). reach is the
// host the player dialed ("": the public host). The first LoopbackMediaPorts go last to a player who dialed a public address:
// the host's own game and the SSH tunnel's players, who dial loopback, a private address or this PC's own (they come from the
// address they dialed), may reach no others.
func (m *mediaServer) open(callid, room, user, resource, reach string, from netip.Addr) (*leg, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ofUser, ofIP := 0, 0
	for _, l := range m.legs {
		if l.user == user {
			ofUser++
		}
		if l.want == from {
			ofIP++
		}
	}
	if ofUser >= callsPerAccount {
		return nil, callLimit{"account", ofUser}
	}
	if ofIP >= m.perIP {
		return nil, callLimit{"address", ofIP}
	}
	ports, first := m.hi-m.lo+1, 0
	if a, err := netip.ParseAddr(reach); err == nil && !a.IsPrivate() && !a.IsLoopback() && a != from {
		first = LoopbackMediaPorts
	}
	for i := range ports {
		port := m.lo + (first+i)%ports
		if _, used := m.legs[port]; used {
			continue
		}
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(m.bind), Port: port})
		if err != nil {
			continue
		}
		var r [4]byte
		rand.Read(r[:])
		l := &leg{srv: m, callid: callid, room: room, user: user, resource: resource, port: port, conn: conn, want: from,
			opened: time.Now(), stop: make(chan struct{}), ssrc: binary.BigEndian.Uint32(r[:])}
		l.last.Store(l.opened.UnixNano())
		m.legs[port] = l
		go l.contained(l.run)
		go l.contained(l.ticker) // from the start: a game gone before its first frame leaves the room too (lostAfter)
		m.log.Infof("[voice] %s: call %s in %s on UDP %d", shown(user), shown(callid), shown(room), port)
		return l, nil
	}
	return nil, fmt.Errorf("no free media port in %d-%d", m.lo, m.hi)
}

// callsPerAccount is how many calls one account holds at once, over all its connections: the game holds one per
// channel it is in (its party's, its team's and its match's).
const callsPerAccount = 3

// DefaultCallsPerAddress is how many calls one address holds at once by default: 8 players behind one router, each in a
// party, a team and the match, so that one address takes few of the ports the others' calls need. A host whose players
// share an address (a LAN custom game of 12 players and 6 spectators: 54) raises calls_per_address, and the XMPP
// connections of one address follow it (Config.settings). The calls of the server in all are the ports of its media range.
const DefaultCallsPerAddress = 8 * callsPerAccount

// callLimit is a call refused because its account or its address holds n calls already.
type callLimit struct {
	of string
	n  int
}

func (e callLimit) Error() string { return fmt.Sprintf("%d calls of one %s already", e.n, e.of) }

// contained runs a loop of the call; a panic in it ends the call alone.
func (l *leg) contained(loop func()) {
	if tasks.Contain(l.srv.log, "a voice call", loop) {
		tasks.Contain(l.srv.log, "a voice call's end", func() { l.end("the server failed on it") })
	}
}

// end closes the call and takes its player out of the room, also when the close panics.
func (l *leg) end(why string) {
	defer func() {
		if l.srv.lost != nil {
			l.srv.lost(l)
		}
	}()
	l.close(why)
}

func (l *leg) run() {
	buf := make([]byte, maxDatagram)
	for {
		n, from, err := l.conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			return
		}
		l.packet(buf[:n], from)
	}
}

// packet takes one datagram of the call from from (the per-frame path: no allocation, no lock but each listener's
// own send buffer's, one atomic load for the room's members). pkt is the receive buffer, which a voice frame is
// forwarded from in place.
func (l *leg) packet(pkt []byte, from netip.AddrPort) {
	from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
	own := l.want.IsValid() && l.srv.from(from, l.want)
	l.own = l.own || own
	if !own && !l.tunnel.IsValid() {
		l.crowd = l.crowd || l.other.IsValid() && l.other != from.Addr()
		l.other = from.Addr()
	}
	if !own && !l.tunnelled(from.Addr(), pkt) {
		l.drop("%s: UDP %d took a packet from %s, not from its player's address", shown(l.user), l.port, from)
		return
	}
	f := frameOf(pkt)
	if own && f != nil && l.tunnel.IsValid() {
		l.takeBack(f, binary.BigEndian.Uint32(pkt[8:]))
	}
	if peer := l.peer.Load(); peer == nil || *peer != from {
		if f == nil {
			l.drop("%s: UDP %d took a packet that is no frame from the new port %s", shown(l.user), l.port, from)
			return
		}
		if !l.latch(from, binary.BigEndian.Uint32(pkt[8:]), f) {
			return
		}
		if !own && !l.tunnel.IsValid() {
			l.tunnel = from.Addr()
			l.srv.log.Infof("[voice] %s: the call on UDP %d is taken from %s, a tunnel: nothing came from its player's address", shown(l.user), l.port, from)
		}
	}
	l.in.Add(1)
	now := time.Now().UnixNano()
	if gap := now - l.last.Swap(now); gap > l.quiet.Load() {
		l.quiet.Store(gap)
	}
	if len(pkt) >= rtpHead && pkt[0]>>6 == 2 && pkt[1]&0x7f == ptPing {
		l.pingPacket(pkt, from)
		return
	}
	if f == nil {
		return
	}
	if sender, channel := binary.BigEndian.Uint32(f[4:]), binary.BigEndian.Uint32(f[8:]); sender != l.sender.Load() || channel != l.channel.Load() ||
		binary.BigEndian.Uint32(pkt[8:]) != l.csrc {
		l.refuse("the call's ids changed", sender)
		return
	}
	if len(f) == frameHead { // idle: no voice data, goes nowhere
		return
	}
	r := l.inRoom.Load()
	if r == nil {
		return
	}
	at, ts := time.Now(), binary.BigEndian.Uint32(pkt[4:])
	l.arrived(ts, at)
	markForwarded(f)
	// sent on to the room's members whose ids were accepted (claim): a refused call is in nobody's list and must not
	// listen in unseen
	r.take(l, f, ts, at)
}

// tunnelWait is mediaServer.tunnelAfter: longer than a slow route's first packet takes, and well under the 15 s after which the
// game gives the call up.
const tunnelWait = 3 * time.Second

// tunnelled reports whether pkt, from an address that is not the player's, may be the call's (header above): from the tunnel it
// already has, or a voice frame for a call that has waited tunnelAfter and got nothing from its player's address. A tunnel sends from
// the call's start, so with a stranger who sends too, two other addresses are seen and neither is taken. The frame has to carry the
// room id of the calls the room has. latch then checks the frame's ids as it does any call's first.
func (l *leg) tunnelled(from netip.Addr, pkt []byte) bool {
	if l.tunnel.IsValid() {
		return from == l.tunnel
	}
	if !l.want.IsValid() || l.own || l.crowd || time.Since(l.opened) < l.srv.tunnelAfter {
		return false
	}
	// Restrict fallback tunnel latching to loopback relays or same-prefix NAT peers so arbitrary remote IPs
	// cannot hijack an idle voice call.
	if !from.IsLoopback() && !sameTunnelPrefix(from, l.want) {
		return false
	}
	f := frameOf(pkt)
	if f == nil {
		return false
	}
	channel := binary.BigEndian.Uint32(f[8:])
	members := l.srv.members(l.room)
	return len(members) == 0 || slices.ContainsFunc(members, func(o *leg) bool { return o.channel.Load() == channel })
}

func sameTunnelPrefix(a, b netip.Addr) bool {
	a, b = a.Unmap(), b.Unmap()
	if a.Is4() && b.Is4() {
		return netip.PrefixFrom(a, 24).Masked() == netip.PrefixFrom(b, 24).Masked()
	}
	if a.Is6() && b.Is6() {
		return netip.PrefixFrom(a, 48).Masked() == netip.PrefixFrom(b, 48).Masked()
	}
	return false
}

// takeBack gives a call that another address carries back to its player's own address, which sent the frame f: with other ids than
// that address brought, those leave the room, and latch takes f's as it takes a call's first.
func (l *leg) takeBack(f []byte, ssrc uint32) {
	l.srv.log.Infof("[voice] %s: the call on UDP %d is its player's own address's again, not %s's", shown(l.user), l.port, l.tunnel)
	l.tunnel = netip.Addr{}
	if binary.BigEndian.Uint32(f[4:]) == l.sender.Load() && binary.BigEndian.Uint32(f[8:]) == l.channel.Load() && ssrc == l.csrc {
		return
	}
	gone := rosterFrame([]*leg{l}, false)
	l.peer.Store(nil) // nothing more goes to that address, whether latch takes f or not
	l.srv.mu.Lock()
	l.known.Store(false)
	l.srv.setMembersLocked(l.room)
	l.srv.mu.Unlock()
	if r := l.inRoom.Swap(nil); r != nil {
		r.leave(l)
	}
	for _, o := range l.srv.members(l.room) {
		o.roster(gone)
	}
}

// arrived counts a voice frame of the call's own, its timestamp ts, that came at at into the call's jitter (the receive
// loop's alone).
func (l *leg) arrived(ts uint32, at time.Time) {
	transit := int64(uint32(at.Sub(l.opened).Milliseconds()*32)) - int64(ts)
	if l.jitterSeen {
		d := transit - l.transit
		if d < 0 {
			d = -d
		}
		if d > 32*int64(spurtGap/time.Millisecond) { // a pause or a new clock, not jitter
			d = 0
		}
		l.jitter.Add((d - l.jitter.Load()) / 16)
		if d > l.jitterMost.Load() {
			l.jitterMost.Store(d)
		}
	}
	l.transit, l.jitterSeen = transit, true
}

// latch takes from, a new port of the player's address, as the call's peer when f, the frame it sent in the RTP stream
// ssrc, is the call's own (header above): the call's first peer only with a frame whose sender id claim binds to the
// account, and a later one (the player's NAT moved the call to another port) only with a frame of the call's bound
// sender and room ids in its stream. Anything else is dropped and counted, and the peer stays where it was: a ping or
// a stray packet from the player's address moves nothing.
func (l *leg) latch(from netip.AddrPort, ssrc uint32, f []byte) bool {
	sender, channel := binary.BigEndian.Uint32(f[4:]), binary.BigEndian.Uint32(f[8:])
	if !l.known.Load() {
		if why := l.srv.claim(l, sender, channel, ssrc, l.srv.from(from, l.want)); why != "" {
			l.refuse(why, sender)
			return false
		}
		l.peer.Store(&from)
		l.srv.sharedPeer(l, from)
		l.srv.announce(l)
		return true
	}
	if sender != l.sender.Load() || channel != l.channel.Load() || ssrc != l.csrc {
		l.drop("%s: UDP %d took a frame of other ids from the new port %s", shown(l.user), l.port, from)
		return false
	}
	old := l.peer.Swap(&from)
	l.moves.Add(1)
	l.srv.warn("move "+l.user, "%s: the call on UDP %d moved from %s to %s", shown(l.user), l.port, *old, from)
	l.srv.sharedPeer(l, from)
	return true
}

// sharedPeer warns when another open call takes its packets at the address and port l now sends to: two games behind
// one address that use one local port, of which the system gives the packets of both calls to one, so the other's
// library hears nothing and ends its call ("RTP Timeout", 15 s after its join or 30 s after its last packet).
func (m *mediaServer) sharedPeer(l *leg, to netip.AddrPort) {
	m.mu.Lock()
	other := 0
	for port, o := range m.legs {
		if o != l && o.user != l.user { // one account's calls share its game's port (its party's and its team's room)
			if p := o.peer.Load(); p != nil && *p == to {
				other = port
			}
		}
	}
	m.mu.Unlock()
	if other != 0 {
		m.warn("shared "+to.String(), "%s: the calls on UDP %d and %d both send to %s: one game takes the packets of both",
			shown(l.user), l.port, other, to)
	}
}

// drop counts a packet the call does not take, and logs it the first time and at each power of two.
func (l *leg) drop(format string, args ...any) {
	l.dropped.Add(1)
	l.srv.warn("drop "+l.user, format, args...)
}

// unlist takes the call out of the server's calls and its room's list.
func (l *leg) unlist() {
	l.srv.mu.Lock()
	defer l.srv.mu.Unlock()
	delete(l.srv.legs, l.port)
	if l.known.Load() {
		l.srv.setMembersLocked(l.room)
		l.srv.ids.used(l.user, l.srv.now()) // the account's id holds idGrace from now
	}
}

// close ends a leg and frees its port.
func (l *leg) close(why string) {
	l.once.Do(func() {
		close(l.stop)
		l.conn.Close()
		tasks.Contain(l.srv.log, "a voice call's unlisting", l.unlist) // the rest of its end follows also when one part panics
		if r := l.inRoom.Load(); r != nil {
			r.leave(l)
		}
		if l.known.Load() { // the others are told it left
			tasks.Contain(l.srv.log, "a voice call's leave", func() {
				gone := rosterFrame([]*leg{l}, false)
				for _, o := range l.srv.members(l.room) {
					o.roster(gone)
				}
			})
		}
		l.srv.log.Infof("[voice] %s: call %s ended, %s: %d packets in, %d out, %d forwarded to it, %d left out of a full packet, %d frames refused, %d packets from elsewhere, %d s, its voice's jitter %.1f ms (most %.0f), its game's longest silence %.1f s",
			shown(l.user), shown(l.callid), why, l.in.Load(), l.out.Load(), l.forwarded.Load(), l.overflow.Load(), l.refused.Load(),
			l.dropped.Load(), int(time.Since(l.opened).Seconds()), float64(l.jitter.Load())/32, float64(l.jitterMost.Load())/32,
			time.Duration(max(l.quiet.Load(), time.Now().UnixNano()-l.last.Load())).Seconds())
	})
}
