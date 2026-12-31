// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/workshop"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamhandshake"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/logx"
	"openwatch/internal/replays"
	"openwatch/internal/services"
	"openwatch/internal/tasks"
	"openwatch/internal/telemetry"
	"openwatch/internal/workshopcodes"
)

// Defaults of the Settings' zero fields.
const (
	DefaultHost = "127.0.0.1"
	// DefaultMaxFrame is the longest frame an authenticated client may send for bulk/Workshop uploads. The Workshop
	// editor sends a pasted script's rule tree and text whole (live 2026-11-08: a 65,229-byte frame for a 121-rule
	// script closed the connection at the old 16 KiB); the editor's export of a large script is some 100 KB of text.
	// A longer length closes the connection.
	DefaultMaxFrame = 1 << 20
	// DefaultPreLoginMaxFrame is the longest frame accepted before LoginMessage (21800) completes.
	DefaultPreLoginMaxFrame = 64 << 10
	// DefaultOrdinaryMaxFrame is the longest frame accepted for authenticated ordinary (non-bulk/non-Workshop) messages.
	DefaultOrdinaryMaxFrame = 64 << 10
	// DefaultConnectionsPerSignIn is how many lobby connections one sign-in may hold at once: a client that
	// reconnects while its old connection is still open has two.
	DefaultConnectionsPerSignIn = 2
	// DefaultHandshakesPerAddress is how many handshakes may run at once from one address.
	DefaultHandshakesPerAddress = 4
	// DefaultConnectionsPerAddress is how many lobby connections one address (a loopback one excepted) may hold at once, counting
	// those still in their handshake. A player holds one, two while it reconnects, so a NAT with a full match of 12 players
	// needs at most 24; the bound sits above that.
	DefaultConnectionsPerAddress = 32
	// DefaultMaxConnections is how many lobby connections the server holds at once, whoever opens them: far above the players
	// of a server of this size, far below what the process's goroutines and file handles can take.
	DefaultMaxConnections = 1024
	// ConnectionLogGap is how often a refused address is named in the log.
	ConnectionLogGap = time.Minute
	// DefaultLoginTimeout is how long a connection may go without a login once its handshake is done; the client
	// logs in at once.
	DefaultLoginTimeout = 30 * time.Second
	// DefaultFanOutBurst requests in any DefaultFanOutWindow are what one session may ask of the handlers that send to other
	// players' sessions (Router.AddFanOut). A hand makes a few such requests a second at most (a chat line, an invite, a
	// click in the party panel), so the bound sits far above it and only a client that floods meets it; each player it
	// reaches then gets at most about that many of its frames a second, which any client that reads takes.
	DefaultFanOutBurst  = 50
	DefaultFanOutWindow = time.Second
	// DefaultRequestRate and DefaultRequestBurst bound every message a session sends, whatever its handler: a handler runs under
	// the state lock all sessions share, so a flood of cheap requests would hold up everyone. A login sends a few dozen
	// messages at once and a hand a few a second, so the bound sits far above both. A session past DefaultRequestDropLimit
	// dropped requests is closed.
	DefaultRequestRate      = 100.0
	DefaultRequestBurst     = 400
	DefaultRequestDropLimit = 2000
	// BulkBurst and BulkRate bound the bulk messages of a session (Router.AddBulk): a paste of the largest scripts the editor
	// takes (some 2,500 rule parts for 121 rules) fits the burst several times over.
	BulkBurst = 16384.0
	BulkRate  = 2000.0
	// DefaultChatBurst chat lines and whispers in any DefaultChatWindow are what one session may send, and DefaultChatMaxRunes
	// is the longest line delivered (a longer one is cut): the lines go to every member of the channel.
	DefaultChatBurst    = 10
	DefaultChatWindow   = 10 * time.Second
	DefaultChatMaxRunes = 512
)

// Settings is how the lobby server is configured; zero fields take the defaults.
type Settings struct {
	Host string // the address to listen on (DefaultHost)
	Port int
	// LoginSet is the messages a login sends (content.FullLogin).
	LoginSet             content.LoginSet
	SourceURL            string        // public source URL shown to logged-in players in host mode
	MaxFrame             int           // DefaultMaxFrame
	ConnectionsPerSignIn int           // DefaultConnectionsPerSignIn
	HandshakesPerAddress int           // DefaultHandshakesPerAddress
	LoginTimeout         time.Duration // DefaultLoginTimeout
	// ConnectionsPerAddress bounds the open connections of one non-loopback address, MaxConnections all of them
	// (DefaultConnectionsPerAddress, DefaultMaxConnections). A connection past either is closed before its handshake.
	ConnectionsPerAddress int
	MaxConnections        int
	// FanOutBurst requests in any FanOutWindow are what a session may ask of the handlers that send to other players'
	// sessions (DefaultFanOutBurst, DefaultFanOutWindow). One past the bound is dropped before its handler runs, so that one
	// client cannot queue more for the others than they read.
	FanOutBurst  int
	FanOutWindow time.Duration
	// RequestRate (a second) and RequestBurst bound the messages of one session (DefaultRequestRate); RequestDropLimit is how
	// many it may have dropped before it is closed.
	RequestRate      float64
	RequestBurst     int
	RequestDropLimit int
	// ChatBurst and ChatWindow bound the chat lines and whispers of a session, ChatMaxRunes the length of one.
	ChatBurst    int
	ChatWindow   time.Duration
	ChatMaxRunes int
	// LeaveRules are the penalties for leaving competitive matches early (accounts.DefaultLeaveRules when they have no
	// suspensions).
	LeaveRules accounts.LeaveRules
	// IntegrityMode controls built-in client integrity checks: "" or "off" (default), "log", or "enforce".
	IntegrityMode string
	// IntegrityPollInterval is how often the server probes consented sessions with 38300 commands (never 20819).
	IntegrityPollInterval time.Duration
	// IntegrityHandles enables 38300 command 1 (external handle scan) when IntegrityDenylist is non-empty.
	IntegrityHandles bool
	// IntegrityDenylist lists lowercased base file names flagged as detections by handle and module scans.
	IntegrityDenylist []string
	// IntegrityKey is the ephemeral in-memory secret used for monthly-rotated HMAC ids; generated randomly when empty.
	IntegrityKey []byte
	// IntegrityModules lists PEB module path substrings probed via 38300 command 2.
	IntegrityModules []string
	// IntegrityWindowRules lists window class/title rules armed via 38300 command 3 (always in hash-only mode).
	IntegrityWindowRules []WindowRule
	// IntegrityStrictDLL flags sessions whose launcher-reported own-DLL SHA-256 does not match any known own-dll stamp.
	IntegrityStrictDLL bool
	// IntegrityGameDir is the optional game install directory used to classify moduleLocation as "game-dir".
	IntegrityGameDir string
}

func (s Settings) withDefaults() Settings {
	if s.Host == "" {
		s.Host = DefaultHost
	}
	if s.LoginSet == "" {
		s.LoginSet = content.FullLogin
	}
	if s.MaxFrame <= 0 {
		s.MaxFrame = DefaultMaxFrame
	}
	if s.ConnectionsPerSignIn <= 0 {
		s.ConnectionsPerSignIn = DefaultConnectionsPerSignIn
	}
	if s.HandshakesPerAddress <= 0 {
		s.HandshakesPerAddress = DefaultHandshakesPerAddress
	}
	if s.ConnectionsPerAddress <= 0 {
		s.ConnectionsPerAddress = DefaultConnectionsPerAddress
	}
	if s.MaxConnections <= 0 {
		s.MaxConnections = DefaultMaxConnections
	}
	if s.LoginTimeout <= 0 {
		s.LoginTimeout = DefaultLoginTimeout
	}
	if s.FanOutBurst <= 0 {
		s.FanOutBurst = DefaultFanOutBurst
	}
	if s.FanOutWindow <= 0 {
		s.FanOutWindow = DefaultFanOutWindow
	}
	if s.RequestRate <= 0 {
		s.RequestRate = DefaultRequestRate
	}
	if s.RequestBurst <= 0 {
		s.RequestBurst = DefaultRequestBurst
	}
	if s.RequestDropLimit <= 0 {
		s.RequestDropLimit = DefaultRequestDropLimit
	}
	if s.ChatBurst <= 0 {
		s.ChatBurst = DefaultChatBurst
	}
	if s.ChatWindow <= 0 {
		s.ChatWindow = DefaultChatWindow
	}
	if s.ChatMaxRunes <= 0 {
		s.ChatMaxRunes = DefaultChatMaxRunes
	}
	if s.LeaveRules.Suspensions == nil {
		s.LeaveRules = accounts.DefaultLeaveRules
	}
	s.IntegrityMode = strings.ToLower(strings.TrimSpace(s.IntegrityMode))
	if s.IntegrityMode == "" {
		s.IntegrityMode = IntegrityOff
	}
	if s.IntegrityEnabled() && s.IntegrityPollInterval <= 0 {
		s.IntegrityPollInterval = DefaultIntegrityPollInterval
	}
	if len(s.IntegrityDenylist) > 0 {
		norm := make([]string, 0, len(s.IntegrityDenylist))
		for _, item := range s.IntegrityDenylist {
			if base := strings.ToLower(winBaseName(item)); base != "" {
				norm = append(norm, base)
			}
		}
		s.IntegrityDenylist = norm
	}
	if len(s.IntegrityKey) == 0 {
		s.IntegrityKey = make([]byte, 32)
		_, _ = rand.Read(s.IntegrityKey)
	}
	return s
}

// SignIns is what the lobby needs of the Battle.net sign-in. *signin.Store has it.
type SignIns interface {
	// Keys are the referral keys of a connection id: a lookup without side effects (a jamhandshake.KeySource).
	Keys(cid uint64) (jamhandshake.Keys, error)
	// Account is the account a connection id was issued to.
	Account(cid uint64) (string, bool)
	// CheckSessionKey is the account of the live sign-in whose session key is key.
	CheckSessionKey(key []byte) (account string, ok bool)
	// Patched reports whether the game of a live sign-in, by its connection id, has the install add-on's change.
	Patched(cid uint64) bool
}

type nopLogger struct{}

func (nopLogger) Infof(string, ...any) {}
func (nopLogger) Warnf(string, ...any) {}

// Matchmaker is what the sessions need of the matchmaker; package matchmaker has the whole of it. Its methods are
// called with the state lock held, so they must not take it.
type Matchmaker interface {
	// WaitingRoomCards lists the queue IDs for the available While You Wait cards.
	WaitingRoomCards() []any
	ActiveQueue(account uint64) (key content.Message, elapsed float64)
	InWaitingRoom(account uint64, match gamehost.MatchID) bool
	LeftWaitingRoom(account uint64, match gamehost.MatchID) bool
	// SeatLeft is told that an account's seat is gone (conn: gamehost.Left's), and says whether its game was still to be sent to the match.
	SeatLeft(account uint64, match gamehost.MatchID, conn uint64) bool
	// Cancel takes a party out of the queue.
	Cancel(party *services.Party)
	// Retry places the waiting parties again: of one card, or of all (0).
	Retry(card uint64)
	// SetMap makes every queue play the map the text names (an id or a name), or gives the choice back to each card
	// (matchmaker.NoForcedMap). It returns the forced map's name, "" when none is forced.
	SetMap(query string) (string, error)
	// ForcedMapName is the map every queue plays, "" when none is forced.
	ForcedMapName() string
	// PlayMap starts a match of the map the request names for the player and its group (the .map command) and says which.
	PlayMap(p matchmaker.Player, req matchmaker.MapRequest) (string, error)
	// StartFor starts the Practice Range (practice), the Tutorial (tutorial) or a map for a connected account (the admin
	// surface's start act).
	StartFor(account uint64, what string, req matchmaker.MapRequest) (string, error)
	// PassesEarned is the priority pass pool the account's result of the match pays into, once: false unless a role
	// queue took them into it as All Roles.
	PassesEarned(account uint64, match gamehost.MatchID) (uint64, bool)
	// Rated takes the account's seat rating for the match, once; false for a match the matchmaker did not rate.
	Rated(account uint64, match gamehost.MatchID) (matchmaker.SeatRating, bool)
	// Endorsements says whether the card's matches offer the endorsements after them (the card's m_endorsementsEnabled).
	Endorsements(card uint64) bool
}

// Server is everything the sessions share: data, accounts, services and the connected sessions.
type Server struct {
	Settings Settings
	Schemas  *jamcodec.Schemas
	Items    *catalog.ItemDB
	// GameHeroes is the hero table of the game server, for the chat commands that pick a hero.
	GameHeroes *catalog.GameHeroes
	Content    *content.Content
	Loot       *services.LootBoxEngine
	Shop       *services.ShopService
	Accounts   *accounts.Registry
	Social     *services.Social
	SignIns    SignIns
	Router     *Router
	Log        logx.Logger
	// Clock is the clock (nil: the system's).
	Clock func() time.Time
	// ChatCommands reports whether an account may use the chat commands that change its game (nil: none may).
	ChatCommands func(*accounts.Account) bool
	// AdminAct runs an act of the admin surface for the account whose chat command asks for it. The caller does not hold the
	// state lock: the acts take it.
	AdminAct func(by *accounts.Account, act string, args map[string]string) error

	// Switches are the test switches (OW174_RESTART); nil: none is set.
	Switches func(name string) string
	// RoomJoinDelay is how long a player who joins a custom game room while its match is on sees the room's lobby
	// before the match loads (retail: about a second; HYPOTHESIS, no capture or client value cited); 0 joins at once.
	RoomJoinDelay time.Duration
	// RoomLeaving is told of an account whose session ends while it is in a custom game room (a member of the room's
	// party or a guest of it), before it leaves the room (handlers: it leaves the room's match too); nil: nothing is.
	RoomLeaving func(account uint64, room *services.Party)
	// RoomHandedOver is told of a custom room a departing session's group handed to a guest's group, with the room's
	// players before (handlers: the group's search ends and its members new to the room are sent it); nil: nothing is.
	RoomHandedOver func(owner *services.Party, before []*accounts.Account)
	// RoomChanged is told of a custom room whose departing session gave up its place.
	RoomChanged func(*services.Party)
	// FriendGameDescriptor gives a viewer the lobby data for a friend's Join Game and Spectate actions.
	FriendGameDescriptor func(*Server, *accounts.Account, *accounts.Account) content.Message
	// QueueLeaving ends a party's matchmaking: before a disconnected member leaves it, and before .map takes it to a match.
	QueueLeaving func(*Session, *services.Party)
	// QueueFound is told of an account whose queue's match was found, before its game goes there (handlers: a player
	// of a custom game room leaves the room); nil: nothing is. It runs with the state lock held but not the
	// matchmaker's.
	QueueFound func(account uint64)

	// Game is the game server, or nil when there is none.
	Game       gamehost.GameHost
	Matchmaker Matchmaker
	// ReachHost is the dialed join host for an account (no port); nil or empty falls back to LocalAddr.
	ReachHost func(account string) string
	// GameHost is the game server's host for an account's matches (no port); nil or empty falls back to ReachHost.
	GameHost func(account string) string
	// Voice signs the voice channels' credentials, or is nil when the server has no voice chat.
	Voice Voice
	// WorkshopCodes finds the Workshop export of a retail code that Import Code names and no player shared (handlers'
	// customimport.go); nil: only shared codes import.
	WorkshopCodes *workshopcodes.Fetcher
	// PrepareWorkshop turns the room's finished upload or export into portable rules for its matches.
	PrepareWorkshop func(native json.RawMessage, text string) (json.RawMessage, error)
	// PresetPrepares keeps the last prepare results of presets' Saves and Shares (handlers' custompreset.go).
	PresetPrepares PrepareCache
	// ParseWorkshopSettings reads settings from a text export using the install's language assets.
	ParseWorkshopSettings func(text string) (*workshop.SettingsBlock, error)
	// CaptureDir is where OW174_WORKSHOP_CAPTURE writes the custom game messages clients send (capture.go); "": nowhere.
	CaptureDir string
	// Telemetry keeps the client's telemetry reports (jamgroups.IsTelemetry); nil: they are dropped.
	Telemetry *telemetry.Log
	// Integrity keeps sanitized integrity reports (38201-38203) in private daily files; nil: they are dropped.
	Integrity *telemetry.Log
	// KnownModules holds PE stamps of known release DLLs and optional game binaries used to label 38201 module reports.
	KnownModules []ModuleStamp
	// IntegrityConsent looks up verified integrity consent for an account/sign-in; nil falls back to SignIns/session state.
	IntegrityConsent func(account string, cid uint64) (digest, ownDLLSHA256 string, ok bool)
	// OnIntegrityEnforce runs when IntegrityMode is "enforce" and a confirmed detection occurs on sess.
	OnIntegrityEnforce func(sess *Session, reason string)
	integrity          integrityBudget
	// PlayerReports keeps moderation reports from 27009 in private storage.
	PlayerReports     *telemetry.Log
	playerReportsDay  string
	playerReportCount map[uint64]int
	// VoiceRooms takes an account out of the built-in voice server's room of a party, team or match chat channel it left
	// (services.Social.Left); nil when voice is off or using an external voice provider, whose rooms the lobby cannot
	// touch.
	VoiceRooms VoiceRooms

	// stateMu makes writes from outside the sessions and message handlers take turns on the profiles. Handlers
	// run with it held; code that is not a handler takes it before changing a profile. It is not reentrant. Reach
	// it through LockState, UnlockState and StateLocker.
	stateMu sync.Mutex
	// loginTurn is the logins' queue before stateMu (Session.run).
	loginTurn sync.Mutex
	// LoginLookup runs for each login (21800) before it queues for loginTurn and stateMu, on the session's read loop and
	// without them: it readies on disk what the login's handler reads there (handlers' login.go), so that no other player
	// waits for that disk. The func it returns runs once the handler is done. nil: nothing runs.
	LoginLookup func(s *Session, value jamcodec.Message) (after func())
	// lookupTurn makes the lookups take turns, so that a wave of logins does not crowd the disk: each lookup runs beside
	// the login under stateMu.
	lookupTurn sync.Mutex

	// MatchLobbies is the match id of each account's client's match lobby. It belongs to stateMu.
	MatchLobbies map[uint64][2]int64
	// Rejoins is, by account, the queue match the account's game dropped out of, which it may rejoin (handlers'
	// rejoin.go). It belongs to stateMu.
	Rejoins map[uint64]Rejoin
	// NoShows are the accounts whose game never connected to their last match (gamehost.Left.NoShow), until one connects to a
	// match. It belongs to stateMu.
	NoShows map[uint64]bool
	// RankedLeaves is, by account, what the leave penalties need of its competitive match (handlers' competitive.go). It
	// belongs to stateMu.
	RankedLeaves map[uint64]RankedLeave
	// CancelNotices is, by account with no session at the time, the cheater its match was cancelled for, 0 for an admin's match
	// (handlers' endgame.go).
	// It belongs to stateMu.
	CancelNotices map[uint64]uint64
	// Finished is, by match, how long each player played the matches whose results came in the last
	// accounts.EndorseWithin seconds, and when the last result came: whom a player may endorse after a match (handlers'
	// endorse.go). It belongs to stateMu.
	Finished map[gamehost.MatchID]FinishedMatch

	// VoiceChannels is the voice channel each account's client last reported (51402), by its number. It belongs to
	// stateMu.
	VoiceChannels map[uint64]uint32

	// Replays is the Replays tab's store and where the game fetches a replay from (handlers' replays.go); a nil Store: the
	// tab stays empty.
	Replays Replays
	// SharedCodes maps shared custom-game settings codes to their owner's account name (loaded lazily once and kept
	// current on share) so importCode avoids scanning every profile on disk under stateMu. RetailImportsInFlight bounds
	// concurrent outbound workshop.codes fetches across all sessions. Both belong to stateMu.
	SharedCodes           map[string]string
	SharedCodesLoaded     bool
	RetailImportsInFlight int
	// PresenceRoot is the advertised HTTP root for the client’s activity localization tables.
	PresenceRoot func(signIn uint64) string

	// base is the context game server calls end with (nil: the background).
	base context.Context
	// admit is asked about each loopback connection before its hello is read (nil: every one is taken).
	admit func(net.Conn) error
	// registered is the account registered for a loopback connection's game (nil: none ever is).
	registered func(net.Conn) (string, bool)
	refusals   logx.Limiter

	mu          sync.Mutex // guards sessions, handshakes and bySignIn
	sessions    map[*Session]bool
	handshakes  map[netip.Addr]int // handshakes running, by source address
	bySignIn    map[uint64]int     // live connections, by the connection id of their sign-in
	open        map[netip.Addr]int // open connections, by source address
	openTotal   int
	refusedAt   map[string]time.Time // when an address was last named as refused, bounded
	connections atomic.Int64
}

// FinishedMatch holds completed players and the time the first result arrived.
type FinishedMatch struct {
	At      time.Time
	Players map[uint64]FinishedPlayer
	// NoEndorsements: the match's card (its queue card, else the card whose rules it played) has m_endorsementsEnabled 0.
	NoEndorsements bool
}

type FinishedPlayer struct {
	Played float64
	Team   int // 1-based, 0 for no team
}

// RankedLeave is what the lobby knows of a player's competitive match for the leave penalties.
type RankedLeave struct {
	Match gamehost.MatchID
	Asked bool // the player asked to leave the match, so its going is a leave; a player the server took out did not
	// SafeFrom is when a teammate's leave lets the player leave the match without a leave counted; zero: no teammate left.
	SafeFrom time.Time
	// SafeNoticeIssued says the match may already have shown the safe leave notice.
	SafeNoticeIssued bool
}

type Rejoin struct {
	gamehost.Left
	At      time.Time
	Safe    bool
	Joining bool
}

// New returns a Server over its parts. Handlers are registered afterwards with the Router.
func New(settings Settings, d Deps) *Server {
	s := &Server{
		Settings: settings.withDefaults(), Schemas: d.Schemas, Items: d.Items, GameHeroes: d.GameHeroes, Content: d.Content,
		Loot: d.Loot, Shop: d.Shop, Accounts: d.Accounts, Social: d.Social, SignIns: d.SignIns, Router: NewRouter(),
		Log: d.Log, Clock: d.Clock, Game: d.Game, Voice: d.Voice, VoiceRooms: d.VoiceRooms,
		KnownModules: d.KnownModules, IntegrityConsent: d.IntegrityConsent, OnIntegrityEnforce: d.OnIntegrityEnforce,
		base: d.Context, admit: d.Admit, registered: d.Registered,
		MatchLobbies: map[uint64][2]int64{}, Rejoins: map[uint64]Rejoin{}, NoShows: map[uint64]bool{}, RankedLeaves: map[uint64]RankedLeave{}, CancelNotices: map[uint64]uint64{}, Finished: map[gamehost.MatchID]FinishedMatch{}, VoiceChannels: map[uint64]uint32{}, sessions: map[*Session]bool{},
		handshakes: map[netip.Addr]int{}, bySignIn: map[uint64]int{},
		open: map[netip.Addr]int{}, refusedAt: map[string]time.Time{},
	}
	if s.Content != nil {
		s.Content.Ranked.Places = s.top500Places
	}
	if s.Social != nil {
		s.Social.Left = s.leftChat
		s.Social.FriendActivity = s.friendActivity
	}
	return s
}

// leftChat takes the account out of the voice room of a party, team or match chat channel it left (Social.Left).
func (s *Server) leftChat(accountLo uint64, chat content.Message) {
	if s.VoiceRooms != nil {
		s.VoiceRooms.Leave(accountLo, chat)
	}
	if jamcodec.UintAt(chat, "+0x10") == services.ChannelGroup {
		if sess := s.SessionOf(accountLo); sess != nil {
			s.notifyFriendActivity(sess.Account())
		}
	}
}

// Deps are the parts of a Server that are built from data and settings elsewhere.
type Deps struct {
	Schemas    *jamcodec.Schemas
	Items      *catalog.ItemDB
	GameHeroes *catalog.GameHeroes
	Content    *content.Content
	Loot       *services.LootBoxEngine
	Shop       *services.ShopService
	Accounts   *accounts.Registry
	Social     *services.Social
	SignIns    SignIns
	Log        logx.Logger
	Clock      func() time.Time
	// Context is the server's: calls to the game server end with it (nil: they only time out).
	Context context.Context
	Game    gamehost.GameHost
	// Voice signs the voice channels' credentials (nil: no voice chat).
	Voice Voice
	// VoiceRooms takes accounts out of the built-in voice server's rooms (nil: none).
	VoiceRooms VoiceRooms
	// Admit, when set, is asked about each connection from a loopback address before its hello is read: an error
	// closes it at once, as a local program that is not the game has no business with the lobby. The error says
	// whose connection it was. A connection from another address is counted by its address instead.
	Admit func(net.Conn) error
	// Registered, when set, is the account registered for the game at the other end of a loopback connection (false:
	// none is). A registered game logs in only with a sign-in of that account.
	Registered func(net.Conn) (string, bool)
	// KnownModules holds known release/game PE stamps for tagging 38201 module reports and verifying own-DLL hashes.
	KnownModules []ModuleStamp
	// IntegrityConsent resolves verified integrity consent for an account/sign-in.
	IntegrityConsent func(account string, cid uint64) (digest, ownDLLSHA256 string, ok bool)
	// OnIntegrityEnforce handles enforcement kicks when IntegrityMode is "enforce".
	OnIntegrityEnforce func(sess *Session, reason string)
}

// EnforceIntegrity triggers a one-time enforcement kick for sess when IntegrityMode is "enforce".
// It dispatches asynchronously so callers holding session or state locks cannot deadlock.
func (s *Server) EnforceIntegrity(sess *Session, reason string) {
	if s == nil || sess == nil || s.Settings.IntegrityMode != IntegrityEnforce {
		return
	}
	if !sess.markIntegrityEnforced() {
		return
	}
	cb := s.OnIntegrityEnforce
	go tasks.Contain(sess, "integrity enforcement", func() {
		if cb != nil {
			cb(sess, reason)
			return
		}
		sess.Warnf("[integrity] Enforcing kick (%s)", reason)
		sess.Kick(guidname.TextKickedByAdmin)
	})
}

// VoiceRooms takes an account out of the voice room of a chat channel (app: the built-in voice server's Leave).
type VoiceRooms interface {
	Leave(accountLo uint64, chat content.Message)
}

// Replays is what the Replays tab needs: the replay store, the root URL of the View route (the 51804 roots, ending in a
// slash) and the bound of the code lookups.
type Replays struct {
	Store   *replays.Store
	Root    string
	RootFor func(signIn uint64) string // a lobby referral's root, empty to use Root
	Lookups *replays.Lookups
}

// Voice signs voice chat credentials (internal/voice).
type Voice interface {
	// LoginCredentials answers an account's 51400 of the request number with 51500; dialed is the host the account
	// dialed for sign-in (ReachHost), "" for none.
	LoginCredentials(account uint64, request uint32, dialed string) jamcodec.Message
	// MemberName is the name an account goes by as a member of its voice channels.
	MemberName(account uint64) string
	// ChannelCredentials answers an account's 51401 of the request number for the named channel with 51501; dialed as
	// LoginCredentials's.
	ChannelCredentials(account uint64, request uint32, name, dialed string) jamcodec.Message
}

func (s *Server) log() logx.Logger {
	if s.Log == nil {
		return nopLogger{}
	}
	return s.Log
}

// Now is the current time.
func (s *Server) Now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}

func (s *Server) addSession(sess *Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[sess] = true
}

func (s *Server) removeSession(sess *Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, sess)
}

// Sessions lists the connected sessions.
func (s *Server) Sessions() []*Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Session, 0, len(s.sessions))
	for sess := range s.sessions {
		out = append(out, sess)
	}
	return out
}

// SessionOf is the logged-in session of an account, or nil.
func (s *Server) SessionOf(accountLo uint64) *Session {
	session, ok := s.Social.SessionOf(accountLo)
	if !ok {
		return nil
	}
	sess, _ := session.(*Session)
	return sess
}

// InLobby reports whether an account has a logged-in lobby session.
func (s *Server) InLobby(account string) bool {
	if accounts.ValidName(account) != nil {
		return false
	}
	sess := s.SessionOf(accounts.ID(account))
	return sess != nil && sess.LoggedIn()
}

// Listen binds the lobby port.
func (s *Server) Listen() (net.Listener, error) {
	return net.Listen("tcp", net.JoinHostPort(s.Settings.Host, strconv.Itoa(s.Settings.Port)))
}

// Serve accepts clients until ctx ends; every client gets its own goroutine.
func (s *Server) Serve(ctx context.Context, l net.Listener) error {
	go func() {
		<-ctx.Done()
		l.Close()
	}()
	var clients sync.WaitGroup
	for {
		conn, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				s.log().Infof("Server shutdown.")
				s.closeSessions(&clients)
				return nil
			}
			return err
		}
		clients.Add(1)
		go func() {
			defer clients.Done()
			s.serveClient(conn)
		}()
	}
}

// shutdownGrace is how long a shutdown waits for the sessions to log their players out and save.
const shutdownGrace = 3 * time.Second

// closeSessions drops the connected clients, so that each one's read loop ends and cleans up (the profile is
// saved), and waits a moment for that.
func (s *Server) closeSessions(clients *sync.WaitGroup) {
	for _, sess := range s.Sessions() {
		sess.Disconnect()
	}
	done := make(chan struct{})
	go func() { clients.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(shutdownGrace):
		s.log().Warnf("[lobby] %d s after the shutdown, some clients are still leaving", int(shutdownGrace.Seconds()))
	}
}

func (s *Server) serveClient(conn net.Conn) {
	defer conn.Close()
	defer func() {
		if r := recover(); r != nil {
			s.log().Warnf("[lobby] Connection error: %s\n%s", (&tasks.Panic{Value: r}).Error(), tasks.Stack())
		}
	}()
	if err := s.handleConnection(conn); err != nil {
		// A client that dials the lobby and drops before or during the handshake is normal, for example while it
		// is still finishing the Battle.net login. One line, no traceback.
		s.log().Infof("[lobby] Client disconnected early: %v", err)
	}
}

// Errors of a connection the server closes.
var (
	errBusyAddress = errors.New("lobby: too many handshakes from one address")
	errBusySignIn  = errors.New("lobby: too many connections of one sign-in")
	errNoSignIns   = errors.New("lobby: no sign-in store")
	errBusyServer  = errors.New("lobby: too many connections")
)

type lobbyConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c lobbyConn) Read(p []byte) (int, error) { return c.reader.Read(p) }

func (s *Server) handleConnection(conn net.Conn) error {
	id := int(s.connections.Add(1))
	source := remoteAddr(conn)
	if err := s.holdConnection(source); err != nil {
		s.refuse(source, err)
		return nil
	}
	defer s.releaseConnection(source)
	if s.admit != nil && source.IsLoopback() {
		if err := s.admit(conn); err != nil {
			s.limited(err.Error(), "[lobby #%d] %s refused: %v", id, conn.RemoteAddr(), err)
			return nil
		}
	}
	if !s.startHandshake(source) {
		s.limited("busy "+source.String(), "[lobby #%d] %v (%s)", id, errBusyAddress, source)
		return nil
	}
	pendingHandshake := true
	defer func() {
		if pendingHandshake {
			s.endHandshake(source)
		}
	}()

	handshake := jamhandshake.New()
	deadline := time.Now().Add(handshake.Timeout)
	if err := conn.SetReadDeadline(deadline); err != nil {
		return err
	}
	wire := lobbyConn{Conn: conn, reader: bufio.NewReaderSize(conn, 32)}
	prefix, err := wire.reader.Peek(len(jamhandshake.LobbyStatusHello))
	if err != nil {
		return err
	}
	if string(prefix) == jamhandshake.LobbyStatusHello {
		if s.Social == nil {
			return nil
		}
		if err := conn.SetDeadline(time.Now().Add(jamhandshake.LobbyStatusTimeout)); err != nil {
			return err
		}
		return jamhandshake.ReplyLobbyStatus(wire, s.Social.OnlineCount)
	}
	var registered string
	var hasRegistered bool
	if s.registered != nil && source.IsLoopback() {
		registered, hasRegistered = s.registered(conn)
	}
	s.log().Infof("[lobby #%d] Incoming connection from %s", id, conn.RemoteAddr())
	if s.SignIns == nil {
		return errNoSignIns
	}
	handshake.Timeout = time.Until(deadline)
	if handshake.Timeout <= 0 {
		return context.DeadlineExceeded
	}
	channel, err := handshake.Server(wire, uint32(id), s.SignIns.Keys)
	s.endHandshake(source)
	pendingHandshake = false
	if err != nil {
		// An unknown connection id and a wrong proof are answered alike: the connection closes, nothing is sent.
		if errors.Is(err, jamhandshake.ErrNoKeys) || errors.Is(err, jamhandshake.ErrBadProof) {
			s.log().Infof("[lobby #%d] Handshake refused", id)
			return nil
		}
		// The peer's bytes stay out of the log.
		if errors.Is(err, jamhandshake.ErrBadHello) {
			s.limited("bad hello", "[lobby #%d] Handshake refused: the hello is not the client's", id)
			return nil
		}
		return err
	}
	if !s.holdSignIn(channel.CID) {
		return errBusySignIn
	}
	defer s.releaseSignIn(channel.CID)
	s.log().Infof("[lobby #%d] [+] Handshake complete, waiting for the protocol announcement", id)

	sess := NewSession(s, wire, channel, id)
	sess.registered, sess.hasRegistered = registered, hasRegistered
	s.addSession(sess)
	defer s.removeSession(sess)
	sess.Run()
	return nil
}

// limited logs a line that a peer can repeat: the first time, then at each power of two of its key.
func (s *Server) limited(key, format string, args ...any) {
	if n := s.refusals.Hit(key); n > 0 {
		s.log().Warnf(format+" (x%d)", append(args, n)...)
	}
}

func remoteAddr(conn net.Conn) netip.Addr {
	if addr, err := netip.ParseAddrPort(conn.RemoteAddr().String()); err == nil {
		return addr.Addr().Unmap()
	}
	return netip.Addr{}
}

// holdConnection counts an open connection of an address; it fails when the address (not a loopback one, which is the local
// game or a proxy for many) or the server has its most.
func (s *Server) holdConnection(source netip.Addr) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.openTotal >= s.Settings.MaxConnections {
		return errBusyServer
	}
	if !source.IsLoopback() && s.open[source] >= s.Settings.ConnectionsPerAddress {
		return errBusyAddress
	}
	s.open[source]++
	s.openTotal++
	return nil
}

func (s *Server) releaseConnection(source netip.Addr) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.openTotal--
	if s.open[source]--; s.open[source] <= 0 {
		delete(s.open, source)
	}
}

// refuse logs a refused connection: one line for an address in each ConnectionLogGap, whatever it sends meanwhile.
func (s *Server) refuse(source netip.Addr, err error) {
	now := s.Now()
	s.mu.Lock()
	key := source.String()
	last, seen := s.refusedAt[key]
	due := !seen || now.Sub(last) >= ConnectionLogGap
	if due {
		if len(s.refusedAt) >= 256 {
			for k, t := range s.refusedAt {
				if now.Sub(t) >= ConnectionLogGap {
					delete(s.refusedAt, k)
				}
			}
			if len(s.refusedAt) >= 256 {
				s.refusedAt = map[string]time.Time{}
			}
		}
		s.refusedAt[key] = now
	}
	s.mu.Unlock()
	if due {
		s.log().Warnf("[lobby] %v (%s): refused, further refusals of this address are not logged for %s", err, source, ConnectionLogGap)
	}
}

// startHandshake counts a handshake from an address; false when that address has its most running.
func (s *Server) startHandshake(source netip.Addr) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handshakes[source] >= s.Settings.HandshakesPerAddress {
		return false
	}
	s.handshakes[source]++
	return true
}

func (s *Server) endHandshake(source netip.Addr) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handshakes[source]--; s.handshakes[source] <= 0 {
		delete(s.handshakes, source)
	}
}

// holdSignIn counts a live connection of a sign-in; false when the sign-in has its most.
func (s *Server) holdSignIn(cid uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bySignIn[cid] >= s.Settings.ConnectionsPerSignIn {
		return false
	}
	s.bySignIn[cid]++
	return true
}

func (s *Server) releaseSignIn(cid uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bySignIn[cid]--; s.bySignIn[cid] <= 0 {
		delete(s.bySignIn, cid)
	}
}

// LockState takes the state lock that message handlers run under. It is not reentrant.
func (s *Server) LockState() { s.stateMu.Lock() }

// UnlockState releases the state lock.
func (s *Server) UnlockState() { s.stateMu.Unlock() }

// StateLocker is the state lock as a sync.Locker, for code that takes it on a timer.
func (s *Server) StateLocker() sync.Locker { return &s.stateMu }

// Context is the context a call to the game server is derived from: it ends when the server shuts down.
func (s *Server) Context() context.Context {
	if s.base == nil {
		return context.Background()
	}
	return s.base
}
