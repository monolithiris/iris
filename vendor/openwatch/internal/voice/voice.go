// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package voice answers the client's requests for voice chat credentials with access tokens signed by the key of the
// voice provider in local/voice.json: an external provider ("provider": "vivox") or OpenWatch's own voice server
// ("provider": "builtin", internal/voiceserver), which the lobby runs and whose key is made on this PC.
//
// The client asks (jamgroups.VoiceOut) and the lobby answers (jamgroups.Voice), each answer carrying the request's
// number back; the client drops an answer whose number it did not ask with. Protocol flow:
// - 51400 {+0x78 bool, +0x7C request} asks for the account's login. 51500 answers {+0x78 request, +0x7C u32,
// +0x80 the account's id, +0x90 {player name, login token, server}}: the client matches the request and the account,
// connects to the server and logs in. The built-in server is handed as http://<host>:<port>/api2.
// - 51401 {+0x78 request, +0x80 u64, +0x88 channel name, +0xB0 i32, +0xB4 i32, +0xB8 bool} asks to join a channel.
// 51501 answers {+0x78 request, +0x7C u32, +0x80 channel name, +0xA8 {server, join token, channel URI}}.
// - 51402 {+0x78 str, +0xA0 channel number, +0xA4 chat kind} says which channel the client talks in, again every few
// seconds. 51502 {+0x78 player, +0x88 u64, +0x90 member name, +0xB8 channel number, +0xC0 chat channel, +0xD8 u32}
// maps a channel member to a player; without it the client shows its party as out of voice and takes no unmute.
//
// The client never logs the second string, the secret. +0x7C of an answer is kept by the client with the request; what it means is not known, and 0 is sent.
package voice

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"openwatch/internal/jamcodec"
	"openwatch/internal/voiceserver"
)

// The providers of voice chat.
const (
	ProviderVivox   = "vivox"   // the official Vivox cloud
	ProviderBuiltin = "builtin" // OpenWatch's own voice server (internal/voiceserver)
)

// The built-in server's issuer and domain when the file names none: names the tokens and the SIP addresses carry,
// never looked up (".invalid" is a name that resolves nowhere).
const (
	BuiltinIssuer = "openwatch"
	BuiltinDomain = "voice.openwatch.invalid"
)

// KeyFile is the file next to voice.json that holds the built-in server's key, made once with mode 0600.
const KeyFile = "voice.key"

// KeyVariable, when set, holds the Vivox key instead of the file.
const KeyVariable = "OPENWATCH_VIVOX_KEY"

// DefaultTokenSeconds is how long a token stays good: Vivox asks for short lives, and the client uses each at once.
const DefaultTokenSeconds = 90

// accountHigh is the high half of a Battle.net account's id, as the client holds its own.
const accountHigh uint64 = 0x0100000000000000

// selfTestAddress is the address the DLL's self-test must be refused to reach (dll/policy.cpp).
var selfTestAddress = netip.MustParseAddr("192.0.2.1")

// Config is local/voice.json: the provider, its application, and what of the network the game may reach for it.
type Config struct {
	// Provider is ProviderVivox or ProviderBuiltin; a file without it but with a server is ProviderVivox.
	Provider     string `json:"provider"`
	Server       string `json:"server"` // the Vivox API address, https://...; for builtin, made from the host (UseHost)
	Issuer       string `json:"issuer"`
	Domain       string `json:"domain"`
	Key          string `json:"key"`           // the token signing key; KeyVariable overrides it
	TokenSeconds int    `json:"token_seconds"` // DefaultTokenSeconds when 0
	// AllowNames are the host names the game may resolve for voice; the server's own host is one of them anyway.
	AllowNames []string `json:"allow_names"`
	// AllowNetworks are the address ranges (CIDR) the game may reach for voice: the Vivox media servers, whose
	// addresses come to the client at its login and are not known before.
	AllowNetworks []string `json:"allow_networks"`

	// The built-in server's: PublicHost is the address or host name players reach it at (default: the lobby's own,
	// UseHost); the ports are TCP XMPPPort and HTTPPort and the UDP range MediaPorts [first, last], one port per call
	// (default voiceserver's); CallsPerAddress is how many calls one address holds at once (default
	// voiceserver.DefaultCallsPerAddress).
	PublicHost      string `json:"public_host"`
	XMPPPort        int    `json:"xmpp_port"`
	HTTPPort        int    `json:"http_port"`
	MediaPorts      [2]int `json:"media_ports"`
	CallsPerAddress int    `json:"calls_per_address"`
	// DefaultMediaPorts is set when the file names no media_ports.
	DefaultMediaPorts bool `json:"-"`
	// OneMediaPort is a single media port, which the built-in server does not take: it is refused with a word of
	// media_ports.
	OneMediaPort json.RawMessage `json:"media_port,omitempty"`
	// Dialed is set for a hosted built-in server without public_host (app.startVoice): each player is sent to the host
	// it dialed for sign-in (voiceserver.Config.Dialed), Server serves the players who dialed none.
	Dialed bool `json:"-"`
	// KeyPath is where the built-in server's key is kept: KeyFile next to the settings.
	KeyPath string `json:"-"`
}

// Load reads the file. A file that is not there is no voice: nil and no error. getenv reads KeyVariable, which replaces
// the Vivox key. For the built-in server the key is read from KeyFile next to the file, or made there when it is not
// there yet; it is never logged.
func Load(path string, getenv func(string) string) (*Config, error) {
	return read(path, func(c *Config) error {
		if c.Provider == ProviderVivox || c.Provider == "" && c.Server != "" {
			if key := getenv(KeyVariable); key != "" {
				c.Key = key
			}
		}
		if err := c.check(); err != nil {
			return err
		}
		if c.Provider == ProviderBuiltin {
			key, err := builtinKey(c.KeyPath)
			if err != nil {
				return err
			}
			c.Key = key
		}
		return nil
	})
}

// LoadNetwork reads only what the game may reach for voice: a game that joins another PC's server needs no key. A
// file that is not there is nil and no error.
func LoadNetwork(path string) (*Config, error) {
	return read(path, (*Config).checkNetwork)
}

// Network checks settings that did not come from a file, as LoadNetwork checks a file: those a joined server sends
// with its welcome (signon.VoiceWelcome).
func Network(c Config) (*Config, error) {
	if err := c.checkNetwork(); err != nil {
		return nil, err
	}
	return &c, nil
}

func read(path string, check func(*Config) error) (*Config, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("voice settings: %w", err)
	}
	var c Config
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("voice settings %s: %w", path, err)
	}
	c.KeyPath = filepath.Join(filepath.Dir(path), KeyFile)
	if err := check(&c); err != nil {
		return nil, fmt.Errorf("voice settings %s: %w", path, err)
	}
	return &c, nil
}

func (c *Config) checkNetwork() error {
	if c.Provider == "" && c.Server != "" {
		c.Provider = ProviderVivox // the settings from before there was a choice
	}
	switch c.Provider {
	case ProviderVivox:
		server, err := url.Parse(c.Server)
		if err != nil || server.Scheme != "https" || !hostName(server.Hostname()) {
			return errors.New("server is not an https address with a host name")
		}
	case ProviderBuiltin:
		if err := c.checkBuiltin(); err != nil {
			return err
		}
	default:
		return fmt.Errorf("provider %q is not %q or %q", c.Provider, ProviderVivox, ProviderBuiltin)
	}
	for _, name := range c.AllowNames {
		if !hostName(name) {
			return fmt.Errorf("allow_names: %q is not a host name", name)
		}
	}
	_, err := c.Networks()
	return err
}

// checkBuiltin checks the built-in server's settings and fills in its defaults.
func (c *Config) checkBuiltin() error {
	if c.Server != "" || c.Key != "" {
		return fmt.Errorf("server and key are the Vivox cloud's: the built-in server makes its address and keeps its key in %s", KeyFile)
	}
	if c.PublicHost != "" {
		if ip, err := netip.ParseAddr(c.PublicHost); err == nil {
			if !ip.Is4() || !reachable(ip) {
				return fmt.Errorf("public_host %q is not an IPv4 address players can reach", c.PublicHost)
			}
		} else if !hostName(c.PublicHost) {
			return fmt.Errorf("public_host %q is not an IPv4 address or a host name", c.PublicHost)
		}
		c.PublicHost = strings.ToLower(strings.TrimSuffix(c.PublicHost, "."))
	}
	if c.XMPPPort == 0 {
		c.XMPPPort = voiceserver.DefaultXMPPPort
	}
	if c.HTTPPort == 0 {
		c.HTTPPort = voiceserver.DefaultHTTPPort
	}
	if c.MediaPorts == [2]int{} {
		c.MediaPorts = [2]int{voiceserver.DefaultMediaFirst, voiceserver.DefaultMediaLast}
		c.DefaultMediaPorts = true
	}
	if c.CallsPerAddress == 0 {
		c.CallsPerAddress = voiceserver.DefaultCallsPerAddress
	}
	if len(c.OneMediaPort) > 0 {
		return errors.New("media_port is not a setting: every call takes a port of the UDP range media_ports (default [3850, 4105])")
	}
	for _, p := range []int{c.XMPPPort, c.HTTPPort, c.MediaPorts[0], c.MediaPorts[1]} {
		if p < 1 || p > 65535 {
			return fmt.Errorf("port %d is not from 1 to 65535", p)
		}
	}
	if c.XMPPPort == c.HTTPPort {
		return errors.New("xmpp_port and http_port are one port")
	}
	if c.MediaPorts[1] < c.MediaPorts[0] || c.MediaPorts[1]-c.MediaPorts[0]+1 > voiceserver.MaxMediaPorts {
		return fmt.Errorf("media_ports %v is not a range of 1 to %d ports", c.MediaPorts, voiceserver.MaxMediaPorts)
	}
	if c.CallsPerAddress < 1 || c.CallsPerAddress > voiceserver.MaxMediaPorts {
		return fmt.Errorf("calls_per_address %d is not from 1 to %d", c.CallsPerAddress, voiceserver.MaxMediaPorts)
	}
	if c.Issuer == "" {
		c.Issuer = BuiltinIssuer
	}
	if c.Domain == "" {
		c.Domain = BuiltinDomain
	}
	return nil
}

// reachable is an address a player can be sent to: not loopback, unspecified, multicast or link-local.
func reachable(ip netip.Addr) bool {
	return !ip.IsLoopback() && !ip.IsUnspecified() && !ip.IsMulticast() && !ip.IsLinkLocalUnicast()
}

func (c *Config) check() error {
	if err := c.checkNetwork(); err != nil {
		return err
	}
	if !vivoxName(c.Issuer) || !hostName(c.Domain) {
		return errors.New("issuer or domain is missing or holds characters Vivox does not take")
	}
	if c.Provider == ProviderVivox && c.Key == "" {
		return fmt.Errorf("no key: set key or %s", KeyVariable)
	}
	if c.TokenSeconds < 0 || c.TokenSeconds > 3600 {
		return errors.New("token_seconds is not from 0 to 3600")
	}
	if c.TokenSeconds == 0 {
		c.TokenSeconds = DefaultTokenSeconds
	}
	return nil
}

// Builtin reports whether the settings are the built-in server's.
func (c *Config) Builtin() bool { return c.Provider == ProviderBuiltin }

// Host is the address players reach the built-in server at: PublicHost, else def (the lobby's own host).
func (c *Config) Host(def string) string {
	if c.PublicHost != "" {
		return c.PublicHost
	}
	return def
}

// UseHost makes the built-in server's API base, which the lobby hands the client (51500 +0x90 +0x50):
// http://<Host(def)>:<HTTPPort>/api2.
func (c *Config) UseHost(def string) {
	host := c.Host(def)
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	c.Server = "http://" + host + ":" + strconv.Itoa(c.HTTPPort) + "/api2"
}

// keyBytes is the size of a made key: 256 bits, as HS256 asks.
const keyBytes = 32

// builtinKey reads the built-in server's key from path, or makes it there (mode 0600, created only when absent, so
// that two starts at once keep one key). A key readable by others is refused where the system keeps modes.
func builtinKey(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		b := make([]byte, keyBytes)
		if _, err := rand.Read(b); err != nil {
			return "", fmt.Errorf("making the voice key: %w", err)
		}
		key := base64.RawURLEncoding.EncodeToString(b)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			return builtinKey(path) // made meanwhile by another start
		}
		if err != nil {
			return "", fmt.Errorf("making the voice key: %w", err)
		}
		_, werr := f.WriteString(key + "\n")
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			os.Remove(path)
			return "", fmt.Errorf("making the voice key: %w", werr)
		}
		return key, nil
	}
	if err != nil {
		return "", fmt.Errorf("the voice key: %w", err)
	}
	if runtime.GOOS != "windows" {
		if st, err := os.Stat(path); err == nil && st.Mode().Perm()&0o077 != 0 {
			return "", fmt.Errorf("the voice key %s is readable by others (mode %v)", path, st.Mode().Perm())
		}
	}
	key := strings.TrimSpace(string(raw))
	if len(key) < 32 || strings.ContainsAny(key, " \t\r\n") {
		return "", fmt.Errorf("the voice key %s is not one word of at least 32 characters", path)
	}
	return key, nil
}

// Names are the host names the game may resolve for voice: the Vivox server's host or the built-in server's public
// host when it is a name, and AllowNames.
func (c *Config) Names() []string {
	var names []string
	if c.Builtin() {
		if _, err := netip.ParseAddr(c.PublicHost); err != nil && c.PublicHost != "" {
			names = append(names, c.PublicHost)
		}
	} else {
		server, _ := url.Parse(c.Server)
		names = append(names, strings.ToLower(server.Hostname()))
	}
	for _, name := range c.AllowNames {
		if name = strings.ToLower(strings.TrimSuffix(name, ".")); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// Networks are AllowNetworks, checked: no range wider than a /8 (IPv4) or a /32 (IPv6), and none that holds a
// loopback address or the DLL's self-test address.
func (c *Config) Networks() ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, text := range c.AllowNetworks {
		p, err := netip.ParsePrefix(text)
		if err != nil {
			return nil, fmt.Errorf("allow_networks: %q is not an address range like 203.0.113.0/24", text)
		}
		p = p.Masked()
		if p.Addr().Is4In6() || p.Addr().Zone() != "" {
			return nil, fmt.Errorf("allow_networks: %q: write IPv4 ranges in IPv4 form", text)
		}
		if (p.Addr().Is4() && p.Bits() < 8) || (p.Addr().Is6() && p.Bits() < 32) {
			return nil, fmt.Errorf("allow_networks: %q is wider than a /8 (IPv4) or a /32 (IPv6)", text)
		}
		if p.Contains(netip.MustParseAddr("127.0.0.1")) || p.Contains(netip.IPv6Loopback()) || p.Contains(selfTestAddress) {
			return nil, fmt.Errorf("allow_networks: %q holds a loopback address or the policy's self-test address", text)
		}
		out = append(out, p)
	}
	return out, nil
}

// Signer makes the tokens and the credentials messages.
type Signer struct {
	cfg    Config
	now    func() time.Time
	serial atomic.Uint64 // vxi: a token's number, unique for the key
}

// NewSigner signs with the config. now is the clock (nil: the system's).
func NewSigner(cfg Config, now func() time.Time) *Signer {
	if now == nil {
		now = time.Now
	}
	s := &Signer{cfg: cfg, now: now}
	s.serial.Store(uint64(now().UnixMilli()))
	return s
}

// UserName is the Vivox user of an account.
func UserName(account uint64) string { return fmt.Sprintf("ow%016x", account) }

// ChannelName is the Vivox channel of a channel the client names: the name itself when Vivox takes it, else a hash
// of it, so that every name has one channel.
func ChannelName(name string) string {
	ok := name != "" && len(name) <= 64
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-_.!~()%=+", c)) {
			ok = false
		}
	}
	if ok {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	return "h" + hex.EncodeToString(sum[:16])
}

// ChatChannelName is the name the 1.74 client gives the voice channel of a chat channel it is in ({+0x0 id, +0x10 type,
// +0x14 index}, as 20402 joins it): the standard base64 of the MD5 of the channel's 24 bytes, little endian (the id's low
// and high halves, the type, the index). The party's voice channel is its party chat's (type 4), a team's its team chat's
// (type 5). Measured on the 1.74 client (2026-11-07): joined to the team chat {0x6383B31BD42609A6 0x45391457A91EBF21,
// type 5, index 0}, its 51401 asked for "iR91ZbcRCXPLOUmEIo3m+Q==". About a third of the names hold a '/', which
// ChannelName hashes.
func ChatChannelName(chat jamcodec.Message) string {
	id := jamcodec.MessageAt(chat, "+0x0")
	var b [24]byte
	binary.LittleEndian.PutUint64(b[0:], jamcodec.UintAt(id, "+0x0"))
	binary.LittleEndian.PutUint64(b[8:], jamcodec.UintAt(id, "+0x8"))
	binary.LittleEndian.PutUint32(b[16:], uint32(jamcodec.UintAt(chat, "+0x10")))
	binary.LittleEndian.PutUint32(b[20:], uint32(jamcodec.UintAt(chat, "+0x14")))
	sum := md5.Sum(b[:])
	return base64.StdEncoding.EncodeToString(sum[:])
}

// ChannelNumber is the number the client gives a voice channel of its name (51402 +0xA0, 51502 +0xB8): the FNV-1a hash
// (32 bits) of the name with its top bit cleared. Measured on the 1.74 client (2026-11-08): it reported the channel
// "dkASd9dch/bbWdTAnO4bjw==" as 419504047.
func ChannelNumber(name string) uint32 {
	h := uint32(0x811c9dc5)
	for i := 0; i < len(name); i++ {
		h = (h ^ uint32(name[i])) * 0x01000193
	}
	return h & 0x7FFFFFFF
}

// UserURI is the SIP address of a Vivox user.
func (s *Signer) UserURI(user string) string {
	return "sip:." + s.cfg.Issuer + "." + user + ".@" + s.cfg.Domain
}

// MemberName is the name an account's member of a voice channel goes by in the client: its bare Vivox user name, which
// the client keeps for each member (the fourth value of "MemberAdded" in its log).
func (s *Signer) MemberName(account uint64) string { return UserName(account) }

// ChannelURI is the SIP address of a non-positional Vivox channel.
func (s *Signer) ChannelURI(channel string) string {
	return "sip:confctl-g-" + s.cfg.Issuer + "." + channel + "@" + s.cfg.Domain
}

// claims are a Vivox access token's payload, in the order Vivox's own examples give.
type claims struct {
	Iss string `json:"iss"`
	Exp int64  `json:"exp"`
	Vxa string `json:"vxa"`
	Vxi uint64 `json:"vxi"`
	F   string `json:"f"`
	T   string `json:"t,omitempty"`
	H   string `json:"h,omitempty"` // a login's dialed host, for the built-in server's media answer (voiceserver)
}

// tokenHeader is the token's header: an empty JSON object, base64url.
const tokenHeader = "e30"

// Token is a Vivox access token for the action (login or join) from the user's URI to the channel's ("" for login);
// host is the dialed host a login names ("" for none).
func (s *Signer) Token(action, from, to, host string) string {
	payload, _ := json.Marshal(claims{
		Iss: s.cfg.Issuer, Exp: s.now().Add(time.Duration(s.cfg.TokenSeconds) * time.Second).Unix(),
		Vxa: action, Vxi: s.serial.Add(1), F: from, T: to, H: host,
	})
	signed := tokenHeader + "." + base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(s.cfg.Key))
	mac.Write([]byte(signed))
	return signed + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// server is the API base a player who dialed host is sent to, and the host its login names: with Dialed and a Dialable
// host, http://<host>:<http_port>/api2 and host, else Server and "".
func (s *Signer) server(host string) (string, string) {
	if !s.cfg.Dialed || !voiceserver.Dialable(host) {
		return s.cfg.Server, ""
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(s.cfg.HTTPPort)) + "/api2", host
}

// LoginCredentials is 51500, the answer to an account's 51400 of the request number; dialed is the host the player
// dialed for sign-in ("" for none).
func (s *Signer) LoginCredentials(account uint64, request uint32, dialed string) jamcodec.Message {
	name := UserName(account)
	server, host := s.server(dialed)
	// The client logs in with the bare name and token and connects to server; the voice SDK constructs
	// ".issuer.name." using the issuer claim in the token and matches it against the SIP URI.
	creds := jamcodec.Message{
		"+0x0": name, "+0x28": s.Token("login", s.UserURI(name), "", host), "+0x50": server,
	}
	return jamcodec.Message{"+0x78": request, "+0x7C": 0, "+0x80": jamcodec.ID16Hi(account, accountHigh), "+0x90": creds}
}

// ChannelCredentials is 51501, the answer to an account's 51401 of the request number for the named channel; dialed
// is as LoginCredentials's.
func (s *Signer) ChannelCredentials(account uint64, request uint32, name, dialed string) jamcodec.Message {
	channel := s.ChannelURI(ChannelName(name))
	server, _ := s.server(dialed)
	creds := jamcodec.Message{
		"+0x0": server, "+0x28": s.Token("join", s.UserURI(UserName(account)), channel, ""), "+0x50": channel,
	}
	return jamcodec.Message{"+0x78": request, "+0x7C": 0, "+0x80": name, "+0xA8": creds}
}

// vivoxName is an issuer as Vivox takes it: letters, digits and - _ . (and not empty).
func vivoxName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}

// hostName is a name the DLL takes: letters, digits, hyphens, underscores and dots, no empty part.
func hostName(s string) bool {
	s = strings.TrimSuffix(s, ".")
	if s == "" || len(s) > 253 {
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if label == "" || !vivoxName(label) || strings.Contains(label, ".") {
			return false
		}
	}
	return true
}
