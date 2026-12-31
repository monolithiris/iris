// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package signon is the password sign-in between a player's launcher and the server, and the sealed channels that then
// carry the game's Battle.net streams. The launcher proves the account's password with SRP-6a (package srp) on a
// connection of its own; each Battle.net stream of the game then travels on another connection, sealed by package
// securechan under keys from that sign-in's session and the stream's channel index.
//
// Every connection starts with the five bytes "OWS3" and a kind: 1 for a sign-in, 2 for a channel, 3 for a sign-up
// (signup.go), 4 for the clean-install policy (policy.go), 5 for the freeze probe (fallback.go), 7 for lobby discovery
// (lobby_port.go), 8 for loopback game routing (loopback_game.go), 9 for integrity consent (integrity.go), and 10 for
// server version and lobby info (server_info.go). Numbers are big-endian.
//
//	sign-in, launcher: identity length (1 byte, 1 to 255), identity, A (384 bytes)
//	sign-in, server: status (1 byte: 0 to go on, 1 refused), then salt length (1 byte), salt, iterations (4), B (384)
//	sign-in, launcher: M1 (32 bytes)
//	sign-in, server: status (1 byte: 0 welcome, 1 refused), then M2 (32), session id (16), welcome length (2), welcome, MAC (32)
//	channel, launcher: session id (16), channel index (4), then the sealed channel
//	channel, first sealed frame: applied package SHA-256 (32), all zero for no package
//	channel, subsequent frames: the game's Battle.net stream
//
// The welcome is a small JSON object: where the lobby and the game server are, and where the server's source is
// offered. Its MAC binds the session id, transcript, length and exact JSON to the SRP session key before the
// launcher permits any advertised endpoint. A refusal says nothing more, whatever its reason; an unknown,
// banned or wrong-password sign-in looks and costs the same. A refused channel closes without sending bytes.
package signon

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Loopback and default TCP ports shared by server and client launcher builds.
const (
	Loopback         = "127.0.0.1"
	DefaultPort      = 13726
	DefaultLobbyPort = 13724

	// CurrentServerProtocol is incremented when servers advertise new protocol/security milestones
	// that launchers check when reporting whether a server is out of date.
	// Servers built before version reporting leave ServerProtocol == 0.
	CurrentServerProtocol = 1
)

const (
	magic        = "OWS3"
	kindSignIn   = 1
	kindChannel  = 2
	groupLen     = 384 // the length of A and B
	proofLen     = 32  // M1 and M2
	idLen        = 16  // a session id
	maxIdentity  = 255
	maxJoinHost  = 253 // host without port; DNS label budget
	maxSalt      = 64
	maxWelcome   = 4096
	statusGo     = 0
	statusRefuse = 1
)

func welcomeMAC(key, transcript, id, text []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("openwatch signon v3 welcome\x00"))
	m.Write(transcript)
	m.Write(id)
	m.Write(appendU16(nil, uint16(len(text))))
	m.Write(text)
	return m.Sum(nil)
}

// Welcome is what a signed-in launcher is told: the addresses the game must reach, and where the server offers its
// source.
type Welcome struct {
	Lobby  string `json:"lobby"`            // host:port of the lobby
	Game   string `json:"game"`             // host:port of the game server (UDP)
	Source string `json:"source,omitempty"` // where the server's source is offered
	Name   string `json:"name,omitempty"`   // the server's name
	// Policy is the version of the clean-install policy request the server answers (policy.go), 0 for none. The
	// server sets it from its Config.Policy.
	Policy int `json:"policy,omitempty"`
	// Voice is what a joining game's voice component may reach, from the server's voice settings; nil without voice
	// settings, and from a server older than the field. A joiner that reads none has no voice unless its own settings
	// name it.
	Voice *VoiceWelcome `json:"voice,omitempty"`
	// Fallback is the ssh:// address of the SSH server a launcher whose connection to this server freezes goes through
	// (fallback.go), empty for none. The server sets it from its Config.Fallback.
	Fallback string `json:"fallback,omitempty"`
	// Replay is the root URL of the replay stream route, empty without one.
	Replay string `json:"replay,omitempty"`
	// VoiceTunnel says that the server's game-over-TCP port takes a voice call's datagrams too (dgramtcp.Ports): a
	// launcher in an SSH tunnel carries voice through it only then. False from a server older than the field, whose
	// port would take them for the game's; a server older than the field ignores it, as any field it does not know.
	VoiceTunnel bool `json:"voice_tunnel,omitempty"`
	// Integrity discloses active built-in integrity checks that require explicit player consent before opening channels.
	Integrity *IntegrityDisclosure `json:"integrity,omitempty"`
	// ServerVersion, ServerCommit, and ServerProtocol identify the server build inside the MAC-protected welcome so
	// launchers can reliably tell when a server is out of date. Older servers omit these fields (protocol 0).
	ServerVersion  string `json:"server_version,omitempty"`
	ServerCommit   string `json:"server_commit,omitempty"`
	ServerProtocol int    `json:"server_protocol,omitempty"`
}

// IntegrityScope lists the built-in client integrity checks active on the server.
type IntegrityScope struct {
	CleanInstall bool `json:"clean_install,omitempty"`
	Modules      bool `json:"modules,omitempty"`
	FileCompare  bool `json:"file_compare,omitempty"`
	MemoryChecks bool `json:"memory_checks,omitempty"`
	Attestation  bool `json:"attestation,omitempty"`
	Handles      bool `json:"handles,omitempty"`
	WindowHashes bool `json:"window_hashes,omitempty"`
}

// IntegrityDisclosure describes the server's active integrity policy in Welcome so the launcher can show exact scope
// and collect explicit consent bound to Digest before opening channels.
type IntegrityDisclosure struct {
	Version       int            `json:"version"`
	Mode          string         `json:"mode"` // "log" | "enforce"
	Scope         IntegrityScope `json:"scope"`
	PollSeconds   int            `json:"poll_seconds,omitempty"`
	RetentionDays int            `json:"retention_days,omitempty"`
	PolicyHash    string         `json:"policy_hash,omitempty"`
	Digest        string         `json:"digest"`
}

// ComputeDigest computes the canonical SHA-256 hex digest over {Version, Mode, Scope, RetentionDays}.
func (d *IntegrityDisclosure) ComputeDigest() string {
	if d == nil {
		return ""
	}
	raw, _ := json.Marshal(struct {
		Version       int            `json:"version"`
		Mode          string         `json:"mode"`
		Scope         IntegrityScope `json:"scope"`
		RetentionDays int            `json:"retention_days,omitempty"`
	}{
		Version:       d.Version,
		Mode:          d.Mode,
		Scope:         d.Scope,
		RetentionDays: d.RetentionDays,
	})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// RequiresIntegrityConsent reports whether the server requires explicit integrity consent before opening channels.
func (w Welcome) RequiresIntegrityConsent() bool {
	return w.Integrity != nil && w.Integrity.Mode != "" && w.Integrity.Mode != "off"
}

// Validate checks that an active IntegrityDisclosure uses a supported schema version and mode and that its Digest
// matches ComputeDigest(), preventing a server from altering scope or mode while reusing a previously consented digest.
func (d *IntegrityDisclosure) Validate() error {
	if d == nil || d.Mode == "" || d.Mode == "off" {
		return nil
	}
	if d.Version != IntegrityDisclosureVersion {
		return fmt.Errorf("unsupported integrity disclosure version %d", d.Version)
	}
	if d.Mode != "log" && d.Mode != "enforce" {
		return fmt.Errorf("unsupported integrity disclosure mode %q", d.Mode)
	}
	want := d.ComputeDigest()
	got := strings.TrimSpace(d.Digest)
	if got == "" || !strings.EqualFold(got, want) {
		return errors.New("integrity disclosure digest does not match disclosed policy")
	}
	return nil
}

// VoiceWelcome is the network part of the server's voice settings (internal/voice), never a key. Provider "builtin"
// names the server's own voice server: Host (an IPv4 address or a host name) and its ports (a game reaches a voice
// server on its own PC port by port). Provider "vivox" names the host names and address ranges of the external voice
// provider the game may reach.
type VoiceWelcome struct {
	Provider   string   `json:"provider"`
	Host       string   `json:"host,omitempty"`
	XMPPPort   int      `json:"xmpp_port,omitempty"`
	HTTPPort   int      `json:"http_port,omitempty"`
	MediaPorts [2]int   `json:"media_ports,omitzero"`
	Names      []string `json:"names,omitempty"`
	Networks   []string `json:"networks,omitempty"`
}

// Bytes returns the JSON welcome within the password protocol's size limit.
func (w Welcome) Bytes() ([]byte, error) {
	raw, err := json.Marshal(w)
	if err != nil {
		return nil, err
	}
	if len(raw) > maxWelcome {
		return nil, fmt.Errorf("signon: welcome has %d bytes, maximum %d", len(raw), maxWelcome)
	}
	return raw, nil
}

// ErrSignInFailed is every refused sign-in, whatever its reason: a wrong password, an unknown or banned account, a
// refusal by the server's limits, or a server whose own proof failed.
var ErrSignInFailed = errors.New("signon: sign-in failed")

// ErrChannelRefused is a channel the server closed before it was opened.
var ErrChannelRefused = errors.New("signon: the server refused the channel")

var errProtocol = errors.New("signon: not this protocol")

func readFull(r io.Reader, n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	return b, nil
}

func readByte(r io.Reader) (byte, error) {
	b, err := readFull(r, 1)
	if err != nil {
		return 0, err
	}
	return b[0], nil
}

func appendU16(b []byte, v uint16) []byte { return binary.BigEndian.AppendUint16(b, v) }
func appendU32(b []byte, v uint32) []byte { return binary.BigEndian.AppendUint32(b, v) }
