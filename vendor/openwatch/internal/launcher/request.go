// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package launcher

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// What the launcher hands the DLL's start function, and what the start function hands back (dll/request.h is the other
// side of this). The launcher writes one block into the game's memory and passes its address:
//
//	offset 0 u32 magic "OWSB"
//	offset 4 u32 version, 1
//	offset 8 u32 total size of the block
//	offset 12 u32 length of the request text
//	offset 16 the request text, UTF-8, one setting a line
//	offset A the answer, 64 bytes, zero when written; A is 16 + the request's length rounded up to a multiple of 8
const (
	blockMagic   = 0x4253574F
	blockVersion = 1
	headerSize   = 16
	maxRequest   = 16384
	answerSize   = 64
	answerMagic  = 0x4E41574F
	// ABI is the version of the block and the answer that the DLL must report.
	ABI = 1
	// PolicyHooks is the minimum size of the network policy's required hook set on Windows or Wine (dll/policy*.cpp:
	// 24 for names and other paths, 14 for sockets, 11 for programs), without optional hooks of exports older Windows
	// builds or Wine lack. A DLL that reports a smaller set, even all of it installed, is not this policy.
	PolicyHooks = 49

	// Limits of the request, as the DLL checks them.
	MaxAllow   = 64
	MaxDeny    = 16
	MaxNets    = 32
	MaxNames   = 32
	maxName    = 253
	maxLogPath = 1000
)

// Proto scopes a Deny rule to TCP, UDP, or both transports.
type Proto uint8

const (
	ProtoAny Proto = iota
	ProtoTCP
	ProtoUDP
)

// Deny explicitly blocks an endpoint before Allow, Nets, and own-port rules.
type Deny struct {
	Addr  netip.Addr
	Port  int   // 1 to 65535, or 0 for every port of the address
	Proto Proto // ProtoAny, ProtoTCP, or ProtoUDP
}

// Allow is a destination the game may reach.
type Allow struct {
	Addr    netip.Addr
	Port    int // 1 to 65535, or 0 for every port of the address
	PortEnd int // optional inclusive upper port (>= Port, 1 to 65535); 0 means single Port
}

// AllowNet is a range of destinations the game may reach: /8 to /32 for IPv4 and /32 to /128 for IPv6. The DLL
// refuses a range that holds a loopback address or its self-test's address.
type AllowNet struct {
	Prefix netip.Prefix
	Port   int // 1 to 65535, or 0 for every port
}

// Request is what the DLL is asked to do.
type Request struct {
	Log         string          // where the DLL writes its log: an absolute path
	Instance    int             // which game of this PC this is, 1 to 9
	RelayPort   int             // the loopback port the relay pipes to; 0 for no relay
	RelayWaitMS int             // how long the relay's receive waits for data, 0 to 1000
	BnetPort    int             // the port the client dials for sign-in, 1 to 65535: the relay scans in bursts after a dial of it; 0 for none
	RelayBuild  RelayBuildSpec  // runtime relay build descriptor; zero when no relay build is provided
	WardenBuild WardenBuildSpec // optional runtime Warden guard descriptor; zero when omitted
	UDPBind     netip.Addr      // selected local IPv4 interface for remote game's UDP sockets; zero keeps loopback
	Allow       []Allow         // the destinations the game may reach, apart from the loopback ports it binds itself
	Deny        []Deny          // destinations explicitly refused before Allow and Nets (e.g. direct remote lobby TCP)
	Nets        []AllowNet      // the ranges of destinations the game may reach
	Names       []string        // the host names the game may resolve, apart from localhost
	// HTTPSessions lets the game open WinHTTP sessions (the voice component's HTTP client), without a proxy; their
	// lookups and connects still meet Allow, Nets and Names.
	HTTPSessions bool
	// WildcardBinds keeps a bind to every interface instead of moving it to loopback (the voice component's sockets
	// reach the internet from one); a bind to one other address is still moved and listen still needs loopback.
	WildcardBinds bool
	// SettingsRedirect enables pure Win32 API redirection for client settings files in the DLL.
	SettingsRedirect bool
}

func formatHexU32s(vals []uint32) string {
	var b strings.Builder
	for i, v := range vals {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatUint(uint64(v), 16))
	}
	return b.String()
}

// Text is the request as the DLL reads it, the log line first so that the DLL's log can say which line was wrong.
func (r Request) Text() (string, error) {
	if err := validLogPath(r.Log); err != nil {
		return "", err
	}
	if r.Instance < 1 || r.Instance > 9 {
		return "", fmt.Errorf("the game number is %d, not from 1 to 9", r.Instance)
	}
	if r.RelayPort < 0 || r.RelayPort > 65535 {
		return "", fmt.Errorf("the relay port is %d, not from 1 to 65535", r.RelayPort)
	}
	if r.RelayWaitMS < 0 || r.RelayWaitMS > 1000 {
		return "", fmt.Errorf("the relay's receive wait is %d ms, not from 0 to 1000", r.RelayWaitMS)
	}
	if r.BnetPort < 0 || r.BnetPort > 65535 {
		return "", fmt.Errorf("the sign-in port is %d, not from 1 to 65535", r.BnetPort)
	}
	if r.RelayBuild != (RelayBuildSpec{}) && !r.RelayBuild.Valid() {
		return "", errors.New("incomplete relay build specification")
	}
	if !r.WardenBuild.IsZero() && !r.WardenBuild.Valid() {
		return "", errors.New("incomplete warden build specification")
	}
	if len(r.Allow) > MaxAllow {
		return "", fmt.Errorf("%d allowed destinations, at most %d", len(r.Allow), MaxAllow)
	}
	if len(r.Deny) > MaxDeny {
		return "", fmt.Errorf("%d denied destinations, at most %d", len(r.Deny), MaxDeny)
	}
	if len(r.Nets) > MaxNets {
		return "", fmt.Errorf("%d allowed ranges, at most %d", len(r.Nets), MaxNets)
	}
	if len(r.Names) > MaxNames {
		return "", fmt.Errorf("%d allowed names, at most %d", len(r.Names), MaxNames)
	}
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("log %s", r.Log)
	line("instance %d", r.Instance)
	if r.RelayPort != 0 {
		line("relay-port %d", r.RelayPort)
	}
	line("relay-wait-ms %d", r.RelayWaitMS)
	if r.BnetPort != 0 {
		line("bnet-port %d", r.BnetPort)
	}
	if r.RelayBuild.Valid() {
		s := r.RelayBuild
		line("relay-pe %x %x %x", s.TimeDateStamp, s.SizeOfImage, s.CheckSum)
		line("relay-vtable %x %x", s.StreamTable, s.SSLTable)
		line("relay-stream-slots %s", formatHexU32s(s.StreamSlots[:]))
		line("relay-ssl-slots %s", formatHexU32s(s.SSLSlots[:]))
		line("relay-offsets %x,%x,%x,%x,%x,%x,%x", s.SSLPtr, s.Host, s.Port, s.Flag, s.SockSet, s.Sock, s.StateVFunc)
	}
	if r.WardenBuild.Valid() {
		w := r.WardenBuild
		line("warden-tables %x %x %x", w.SystemTable, w.ListenerTable, w.HandlerTable)
		line("warden-listener-slots %s", formatHexU32s(w.ListenerSlots[:]))
		line("warden-handler-slots %s", formatHexU32s(w.HandlerSlots[:]))
		line("warden-funcs %x %x %x", w.Receive, w.MessageID, w.WardenBlob)
		line("warden-code %s %s %s",
			hex.EncodeToString(w.ReceiveCode[:]),
			hex.EncodeToString(w.MessageIDCode[:]),
			hex.EncodeToString(w.WardenBlobCode[:]))
		line("warden-systems %x %x %x %x %d", w.Systems, w.SystemsKey, w.SystemsMask, w.Group, w.Blocked)
	}
	if r.SettingsRedirect {
		line("settings-redirect on")
	}
	if r.UDPBind.IsValid() {
		if !r.UDPBind.Is4() || r.UDPBind.IsUnspecified() || r.UDPBind.IsLoopback() || r.UDPBind.IsMulticast() ||
			r.UDPBind.IsLinkLocalUnicast() || r.UDPBind == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
			return "", fmt.Errorf("udp bind %v needs a local unicast IPv4 interface", r.UDPBind)
		}
		ip := r.UDPBind.As4()
		if ip[0] == 0 || ip[0] >= 224 {
			return "", fmt.Errorf("udp bind %v is not a usable unicast IPv4 interface", r.UDPBind)
		}
		line("udp-bind %s", r.UDPBind)
	}
	for _, a := range r.Allow {
		if !a.Addr.IsValid() || a.Addr.Zone() != "" {
			return "", fmt.Errorf("allowed destination %v: not an address without a zone", a.Addr)
		}
		if a.Port < 0 || a.Port > 65535 {
			return "", fmt.Errorf("allowed destination %v: port %d", a.Addr, a.Port)
		}
		if a.PortEnd < 0 || a.PortEnd > 65535 || (a.PortEnd != 0 && (a.Port == 0 || a.PortEnd < a.Port)) {
			return "", fmt.Errorf("allowed destination %v: port range %d-%d", a.Addr, a.Port, a.PortEnd)
		}
		port := "*"
		if a.Port != 0 {
			if a.PortEnd > a.Port {
				port = fmt.Sprintf("%d-%d", a.Port, a.PortEnd)
			} else {
				port = strconv.Itoa(a.Port)
			}
		}
		line("allow %s %s", a.Addr.Unmap(), port)
	}
	for _, d := range r.Deny {
		if !d.Addr.IsValid() || d.Addr.Zone() != "" {
			return "", fmt.Errorf("denied destination %v: not an address without a zone", d.Addr)
		}
		if d.Port < 0 || d.Port > 65535 {
			return "", fmt.Errorf("denied destination %v: port %d", d.Addr, d.Port)
		}
		key := "deny"
		switch d.Proto {
		case ProtoAny:
		case ProtoTCP:
			key = "deny-tcp"
		case ProtoUDP:
			key = "deny-udp"
		default:
			return "", fmt.Errorf("denied destination %v: unknown protocol %d", d.Addr, d.Proto)
		}
		port := "*"
		if d.Port != 0 {
			port = strconv.Itoa(d.Port)
		}
		line("%s %s %s", key, d.Addr.Unmap(), port)
	}
	for _, n := range r.Nets {
		p := n.Prefix
		if !p.IsValid() || p.Addr().Zone() != "" || p.Addr().Is4In6() {
			return "", fmt.Errorf("allowed range %v: not an IPv4 or IPv6 range without a zone", p)
		}
		if (p.Addr().Is4() && p.Bits() < 8) || (p.Addr().Is6() && p.Bits() < 32) {
			return "", fmt.Errorf("allowed range %v: wider than a /8 (IPv4) or a /32 (IPv6)", p)
		}
		if n.Port < 0 || n.Port > 65535 {
			return "", fmt.Errorf("allowed range %v: port %d", p, n.Port)
		}
		port := "*"
		if n.Port != 0 {
			port = strconv.Itoa(n.Port)
		}
		line("allow-net %s %s", p.Masked(), port)
	}
	for _, name := range r.Names {
		if !ValidHostName(name) {
			return "", fmt.Errorf("allowed name %q: not a host name", name)
		}
		line("name %s", name)
	}
	if r.HTTPSessions {
		line("http-sessions allow")
	}
	if r.WildcardBinds {
		line("wildcard-binds allow")
	}
	if b.Len() > maxRequest {
		return "", fmt.Errorf("the request is %d bytes, at most %d", b.Len(), maxRequest)
	}
	return b.String(), nil
}

func validLogPath(path string) error {
	switch {
	case path == "":
		return fmt.Errorf("the DLL's log path is empty")
	case !utf8.ValidString(path), len(utf16.Encode([]rune(path))) > maxLogPath:
		return fmt.Errorf("the DLL's log path is not valid text or is too long")
	case !(len(path) > 2 && path[1] == ':' && path[2] == '\\' && isLetter(path[0])) && !strings.HasPrefix(path, `\\`):
		return fmt.Errorf("the DLL's log path %q is not absolute", path)
	}
	for _, c := range path {
		if c < 0x20 || c == 0x7f {
			return fmt.Errorf("the DLL's log path holds a control character")
		}
	}
	return nil
}

func isLetter(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

// ValidHostName is what the DLL takes for a name: letters, digits, hyphens, underscores and dots, no empty part, at most
// 253 characters.
func ValidHostName(name string) bool {
	name = strings.TrimSuffix(name, ".") // one trailing dot is the root, and is allowed
	if name == "" || strings.HasSuffix(name, ".") || len(name) > maxName {
		return false
	}
	previous := byte('.')
	for i := 0; i < len(name); i++ {
		c := name[i]
		ok := isLetter(c) || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.'
		if !ok || (c == '.' && previous == '.') {
			return false
		}
		previous = c
	}
	return true
}

// AnswerOffset is where the answer starts in the block of a request of this length.
func AnswerOffset(requestLen int) int { return (headerSize + requestLen + 7) &^ 7 }

// Block is the memory to write into the game: the header, the request, and room for the answer.
func (r Request) Block() ([]byte, error) {
	text, err := r.Text()
	if err != nil {
		return nil, err
	}
	at := AnswerOffset(len(text))
	block := make([]byte, at+answerSize)
	binary.LittleEndian.PutUint32(block[0:], blockMagic)
	binary.LittleEndian.PutUint32(block[4:], blockVersion)
	binary.LittleEndian.PutUint32(block[8:], uint32(len(block)))
	binary.LittleEndian.PutUint32(block[12:], uint32(len(text)))
	copy(block[headerSize:], text)
	return block, nil
}

// Bytes is an alias for Block, returning the encoded OWSB request block ready to write into the game.
func (r Request) Bytes() ([]byte, error) { return r.Block() }

// Statuses of the DLL's start function (dll/request.h).
const (
	StatusOK            = 0
	StatusBadBlock      = 0x4F570001
	StatusLogFailed     = 0x4F570002
	StatusHookInit      = 0x4F570003
	StatusHookCreate    = 0x4F570004
	StatusHookEnable    = 0x4F570005
	StatusFault         = 0x4F570006
	StatusStartedBefore = 0x4F570007
	StatusBadRequest    = 0x4F570008
	StatusSelfTest      = 0x4F570009
)

// StatusText says what a status of the start function means.
func StatusText(status uint32) string {
	switch status {
	case StatusOK:
		return "started"
	case StatusBadBlock:
		return "the request block was not whole"
	case StatusLogFailed:
		return "the DLL could not open its log"
	case StatusHookInit:
		return "the hooking library would not start"
	case StatusHookCreate:
		return "a hook could not be made"
	case StatusHookEnable:
		return "the hooks could not be turned on"
	case StatusFault:
		return "the start function failed with an exception"
	case StatusStartedBefore:
		return "the DLL was started before"
	case StatusBadRequest:
		return "the request was refused"
	case StatusSelfTest:
		return "the policy's self-test failed"
	}
	return fmt.Sprintf("unknown status 0x%X", status)
}

// The relay's state in the answer.
const (
	RelayOff      = 0 // not started
	RelayArmed    = 1 // scanning for the client's sign-in stream
	RelayMismatch = 2 // this is not the build the relay is made for; nothing was swapped
	RelayNotAsked = 3 // the request names no relay port
)

// RelayText says what a relay state means.
func RelayText(state uint8) string {
	switch state {
	case RelayOff:
		return "not started"
	case RelayArmed:
		return "armed"
	case RelayMismatch:
		return "left off: this is not the build it is made for"
	case RelayNotAsked:
		return "not asked for"
	}
	return fmt.Sprintf("unknown state %d", state)
}

// Answer is what the DLL reports about its start.
type Answer struct {
	Magic           uint32
	Status          uint32
	HooksExpected   uint16
	HooksInstalled  uint16
	RelayState      uint8
	PolicyInstalled uint8
	Detail          uint32
	ABI             uint32
	Commit          string
}

// ParseAnswer reads the 64 bytes of the answer.
func ParseAnswer(b []byte) (Answer, error) {
	if len(b) != answerSize {
		return Answer{}, fmt.Errorf("the answer is %d bytes, not %d", len(b), answerSize)
	}
	a := Answer{
		Magic:           binary.LittleEndian.Uint32(b[0:]),
		Status:          binary.LittleEndian.Uint32(b[4:]),
		HooksExpected:   binary.LittleEndian.Uint16(b[8:]),
		HooksInstalled:  binary.LittleEndian.Uint16(b[10:]),
		RelayState:      b[12],
		PolicyInstalled: b[13],
		Detail:          binary.LittleEndian.Uint32(b[16:]),
		ABI:             binary.LittleEndian.Uint32(b[20:]),
	}
	commit := b[32:64]
	if i := indexZero(commit); i >= 0 {
		commit = commit[:i]
	}
	a.Commit = string(commit)
	return a, nil
}

func indexZero(b []byte) int {
	for i, c := range b {
		if c == 0 {
			return i
		}
	}
	return -1
}
