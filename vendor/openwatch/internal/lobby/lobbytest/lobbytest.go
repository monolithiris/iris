// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package lobbytest is a lobby server with a sign-in store, a fake game host and a fake game client that speaks
// the real wire protocol to it, for tests of the lobby and its handlers. The client signs in, does the handshake
// with its sign-in's keys, announces its protocol groups and then sends and receives decoded messages.
package lobbytest

import (
	"context"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/fakeclient"
	"openwatch/internal/gamehost"
	"openwatch/internal/gamehost/fake"
	"openwatch/internal/jamcipher"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamframe"
	"openwatch/internal/jamgroups"
	"openwatch/internal/jamhandshake"
	"openwatch/internal/lobby"
	"openwatch/internal/paths"
	"openwatch/internal/services"
	"openwatch/internal/signin"
)

// FindData looks for the data folder in the working directory and the ones above it.
func FindData(t testing.TB) string {
	t.Helper()
	dir, err := paths.FindData()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// Now is the time of every test: the clock the content and the server use.
const Now = 1_800_000_000

// GamePort is the fake game host's port.
const GamePort = 3730

type shared struct {
	schemas *jamcodec.Schemas
	items   *catalog.ItemDB
	heroes  *catalog.GameHeroes
}

var (
	loadMu sync.Mutex
	loaded = map[string]*shared{}
)

func load(dataDir string) (*shared, error) {
	loadMu.Lock()
	defer loadMu.Unlock()
	if d, ok := loaded[dataDir]; ok {
		return d, nil
	}
	d := &shared{}
	raw, err := os.ReadFile(filepath.Join(dataDir, "schemas_174.json"))
	if err != nil {
		return nil, err
	}
	if d.schemas, err = jamcodec.Load(raw); err != nil {
		return nil, err
	}
	if d.items, err = catalog.LoadItems(dataDir); err != nil {
		return nil, err
	}
	if d.heroes, err = catalog.LoadGameHeroes(dataDir); err != nil {
		return nil, err
	}
	loaded[dataDir] = d
	return d, nil
}

// Log collects the lines the server writes.
type Log struct {
	mu    sync.Mutex // guards lines
	lines []string
}

func (l *Log) add(prefix, format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, prefix+fmt.Sprintf(format, args...))
}

// Infof implements logx.Logger.
func (l *Log) Infof(format string, args ...any) { l.add("", format, args...) }

// Warnf implements logx.Logger.
func (l *Log) Warnf(format string, args ...any) { l.add("! ", format, args...) }

// Text is everything logged so far.
func (l *Log) Text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

// Options say how Start builds a lobby.
type Options struct {
	DataDir  string               // the data folder
	Dir      string               // the folder the profiles go in
	Register func(*lobby.Server)  // adds the message handlers (nil: none)
	Settings lobby.Settings       // the server's settings; Host and Port are set to a free loopback port
	Admit    func(net.Conn) error // asked about each loopback connection (nil: every one is taken)
	Host     gamehost.GameHost    // the game server the lobby calls (nil: the fake, Lobby.Game)
}

// Lobby is a lobby server on a free loopback port, with a sign-in store and everything else around it faked.
type Lobby struct {
	Server   *lobby.Server
	Registry *accounts.Registry
	SignIns  *signin.Store
	Game     *fake.Host
	Log      *Log
	Addr     string

	cancel context.CancelFunc
	served chan struct{} // closed when Serve returns
}

// closeWait bounds how long Close waits for the sessions to end once Serve has returned.
const closeWait = 30 * time.Second

// Start builds a lobby over the data folder and serves it until Close.
func Start(o Options) (*Lobby, error) {
	if jamhandshake.DefaultStateBlobKey() == nil {
		// Deterministic synthetic test key so in-process lobby tests run without a local game client profile.
		testKey := make([]byte, jamhandshake.StateBlobKeySize)
		for i := range testKey {
			testKey[i] = byte(i + 1)
		}
		_ = jamhandshake.SetDefaultStateBlobKey(testKey)
	}
	d, err := load(o.DataDir)
	if err != nil {
		return nil, err
	}
	l := &Lobby{Log: &Log{}, Game: fake.New(gamehost.HostInfo{Host: "127.0.0.1", Port: GamePort})}
	template := filepath.Join(o.Dir, "template.json")
	if err := accounts.Default().Save(template); err != nil {
		return nil, err
	}
	if l.Registry, err = accounts.NewRegistry(filepath.Join(o.Dir, "profiles"), template, nil); err != nil {
		return nil, err
	}
	clock := func() float64 { return Now }
	c, err := content.New(d.schemas, d.items, clock, func(int) int { return 0 }, o.DataDir)
	if err != nil {
		return nil, err
	}
	now := func() time.Time { return time.Unix(Now, 0) }
	l.SignIns = signin.New(signin.Config{Now: now})
	social := services.NewSocial(l.Registry, c, nil, now)
	loot := services.NewLootBoxEngine(c.Collection, d.items, rand.New(rand.NewPCG(1, 2)), nil)
	shop := services.NewShopService(c.Collection, d.items)

	settings := o.Settings
	settings.Host, settings.Port = "127.0.0.1", 0
	var host gamehost.GameHost = l.Game
	if o.Host != nil {
		host = o.Host
	}
	l.Server = lobby.New(settings, lobby.Deps{
		Schemas: d.schemas, Items: d.items, GameHeroes: d.heroes, Content: c, Loot: loot, Shop: shop,
		Accounts: l.Registry, Social: social, SignIns: l.SignIns, Log: l.Log, Game: host, Clock: now,
		Admit: o.Admit,
	})
	if o.Register != nil {
		o.Register(l.Server)
	}
	listener, err := l.Server.Listen()
	if err != nil {
		return nil, err
	}
	l.Addr = listener.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	l.cancel, l.served = cancel, make(chan struct{})
	go func() {
		_ = l.Server.Serve(ctx, listener)
		close(l.served)
	}()
	return l, nil
}

// SignIn issues a sign-in for an account, as the login service side does.
func (l *Lobby) SignIn(account string) (fakeclient.SignIn, error) {
	issued, err := l.SignIns.Issue(account)
	if err != nil {
		return fakeclient.SignIn{}, err
	}
	return fakeclient.SignIn{CID: issued.CID, Keys: issued.Keys, SessionKey: issued.SessionKey[:]}, nil
}

// SignInPatched is SignIn for a game that has, or has not, the change of the install add-on.
func (l *Lobby) SignInPatched(account string, patched bool) (fakeclient.SignIn, error) {
	issued, err := l.SignIns.IssuePatched(account, patched)
	if err != nil {
		return fakeclient.SignIn{}, err
	}
	return fakeclient.SignIn{CID: issued.CID, Keys: issued.Keys, SessionKey: issued.SessionKey[:]}, nil
}

// Close stops the server and waits for Serve to return and for its sessions to end; a session saves its profile when it
// ends, so nothing writes into the folder once Close returns. Sessions a test runs over its own connections are the
// test's to wait for.
func (l *Lobby) Close() {
	l.cancel()
	<-l.served
	for deadline := time.Now().Add(closeWait); len(l.Server.Sessions()) > 0 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
}

// Harness is a Lobby for one test, with the clients the test dialed.
type Harness struct {
	*Lobby
	T   testing.TB
	Dir string

	clients []*Client
	mu      sync.Mutex // guards clients
}

// New starts a lobby server for the test. register adds the message handlers (nil: none); dataDir is the data
// folder (empty: the repository's).
func New(t testing.TB, dataDir string, register func(*lobby.Server)) *Harness {
	t.Helper()
	return NewWith(t, dataDir, register, lobby.Settings{})
}

// NewWith is New with the server's settings.
func NewWith(t testing.TB, dataDir string, register func(*lobby.Server), settings lobby.Settings) *Harness {
	t.Helper()
	return newHarness(t, Options{DataDir: dataDir, Register: register, Settings: settings})
}

// NewOver is a harness built from the options, such as a lobby over a real game server (Options.Host).
func NewOver(t testing.TB, o Options) *Harness {
	t.Helper()
	return newHarness(t, o)
}

// NewAdmitting is a harness whose server asks admit about each loopback connection, with no message handlers.
func NewAdmitting(t testing.TB, settings lobby.Settings, admit func(net.Conn) error) *Harness {
	t.Helper()
	return newHarness(t, Options{Settings: settings, Admit: admit})
}

func newHarness(t testing.TB, o Options) *Harness {
	t.Helper()
	if o.DataDir == "" {
		o.DataDir = FindData(t)
	}
	h := &Harness{T: t, Dir: t.TempDir()}
	o.Dir = h.Dir
	l, err := Start(o)
	if err != nil {
		t.Fatal(err)
	}
	h.Lobby = l
	t.Cleanup(h.Close)
	return h
}

// Close stops the server and closes the clients.
func (h *Harness) Close() {
	h.mu.Lock()
	clients := h.clients
	h.clients = nil
	h.mu.Unlock()
	for _, c := range clients {
		c.Close()
	}
	h.Lobby.Close()
}

// Received is a message the client got.
type Received struct {
	CRC, ID uint32
	Value   jamcodec.Message
	Err     error
}

// Client is a game client connected to the harness.
type Client struct {
	h *Harness
	// SignIn is the sign-in the client connected with.
	SignIn  fakeclient.SignIn
	conn    net.Conn
	tx, rx  *jamcipher.Cipher
	groups  []uint32
	msgs    chan Received
	control chan []byte
	writeMu sync.Mutex // guards tx and writes to the connection: a frame is encrypted and goes out whole, in turn
}

// Dial signs in as Alpha, connects a client, does the handshake and announces every protocol group.
func (h *Harness) Dial() *Client {
	h.T.Helper()
	return h.DialAs("Alpha")
}

// DialAs signs in as the account, connects a client, does the handshake and announces every protocol group.
func (h *Harness) DialAs(account string) *Client {
	h.T.Helper()
	signIn, err := h.SignIn(account)
	if err != nil {
		h.T.Fatal(err)
	}
	return h.DialSignIn(signIn)
}

// DialSignIn connects a client with a sign-in, does the handshake and announces every protocol group.
func (h *Harness) DialSignIn(signIn fakeclient.SignIn) *Client {
	h.T.Helper()
	conn, err := net.Dial("tcp", h.Addr)
	if err != nil {
		h.T.Fatal(err)
	}
	c := &Client{h: h, SignIn: signIn, conn: conn, msgs: make(chan Received, 1024), control: make(chan []byte, 16)}
	if c.tx, c.rx, err = fakeclient.Handshake(conn, signIn.CID, signIn.Keys); err != nil {
		conn.Close()
		c.fatal("handshake: %v", err)
	}
	c.announce(h.Server.Schemas.Groups())
	h.mu.Lock()
	h.clients = append(h.clients, c)
	h.mu.Unlock()
	return c
}

func (c *Client) fatal(format string, args ...any) {
	c.h.T.Helper()
	c.h.T.Fatalf(format+"\nserver log:\n"+c.h.Log.Text(), args...)
}

func (c *Client) announce(groups []uint32) {
	c.h.T.Helper()
	c.groups = groups
	payload := []byte{jamframe.ControlWire, jamframe.Announce}
	payload = binary.LittleEndian.AppendUint32(payload, uint32(len(groups)))
	for _, g := range groups {
		payload = binary.LittleEndian.AppendUint32(payload, g)
	}
	c.sendPayload(payload)
	go c.readLoop()
	select {
	case got := <-c.control:
		if string(got) != string(jamframe.Connected) {
			c.fatal("the reply to the announcement is %x", got)
		}
	case <-time.After(10 * time.Second):
		c.fatal("no CONNECTED after the announcement")
	}
}

func (c *Client) sendPayload(payload []byte) {
	c.h.T.Helper()
	if err := c.write(payload); err != nil {
		c.fatal("send: %v", err)
	}
}

// SendRaw sends one payload in its frame (a test of what the server does with bytes no client sends). It may be called
// from any goroutine.
func (c *Client) SendRaw(payload []byte) error { return c.write(payload) }

// write frames and encrypts one payload and writes it, as one step under writeMu, so that the frames leave in the order
// the cipher made them.
func (c *Client) write(payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	frame, err := jamframe.Encode(c.tx, payload)
	if err != nil {
		return err
	}
	_, err = c.conn.Write(frame)
	return err
}

func (c *Client) readLoop() {
	reader := jamframe.NewReader(c.rx)
	buf := make([]byte, 65536)
	for {
		n, err := c.conn.Read(buf)
		for _, frame := range reader.Feed(buf[:n]) {
			c.deliver(frame)
		}
		if err != nil {
			close(c.msgs)
			return
		}
	}
}

func (c *Client) deliver(frame []byte) {
	if len(frame) < 2 {
		return
	}
	wire := int(frame[0])
	if wire == jamframe.ControlWire {
		select {
		case c.control <- append([]byte(nil), frame[:2]...):
		default:
		}
		return
	}
	if wire > len(c.groups) {
		c.msgs <- Received{Err: fmt.Errorf("wire %d is past the %d groups announced", wire, len(c.groups))}
		return
	}
	crc := c.groups[wire-1]
	schemas := c.h.Server.Schemas
	id, body, err := schemas.Split(crc, frame)
	if err != nil {
		c.msgs <- Received{CRC: crc, Err: err}
		return
	}
	value, err := schemas.Decode(crc, id, body, true)
	c.msgs <- Received{CRC: crc, ID: id, Value: value, Err: err}
}

// Send sends a message to the server.
func (c *Client) Send(crc, id uint32, value jamcodec.Message) {
	c.h.T.Helper()
	wire := 0
	for i, g := range c.groups {
		if g == crc {
			wire = i + 1
		}
	}
	if wire == 0 {
		c.fatal("group %08X is not announced", crc)
	}
	schemas := c.h.Server.Schemas
	header, err := schemas.Header(crc, byte(wire), id)
	if err != nil {
		c.fatal("%v", err)
	}
	body, err := schemas.Encode(crc, id, value)
	if err != nil {
		c.fatal("encode %08X/%d: %v", crc, id, err)
	}
	c.sendPayload(append(header, body...))
}

// SendControl sends a control frame (wire 0).
func (c *Client) SendControl(payload []byte) { c.sendPayload(payload) }

// ControlReply waits for the next control frame the server sends.
func (c *Client) ControlReply() []byte {
	c.h.T.Helper()
	select {
	case b := <-c.control:
		return b
	case <-time.After(10 * time.Second):
		c.fatal("no control frame arrived")
	}
	return nil
}

// Next waits for the next message, up to d. ok is false on a timeout or when the connection ended.
func (c *Client) Next(d time.Duration) (Received, bool) {
	select {
	case m, ok := <-c.msgs:
		return m, ok
	case <-time.After(d):
		return Received{}, false
	}
}

// Expect reads messages until one with this group and id arrives, and fails the test if it takes too long. The
// messages before it are dropped.
func (c *Client) Expect(crc, id uint32) Received {
	c.h.T.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case m, ok := <-c.msgs:
			if !ok {
				c.fatal("the connection ended while waiting for %08X/%d", crc, id)
			}
			if m.Err != nil {
				c.fatal("a message could not be decoded: %v", m.Err)
			}
			if m.CRC == crc && m.ID == id {
				return m
			}
		case <-deadline:
			c.fatal("no %08X/%d arrived", crc, id)
		}
	}
}

// Collect reads every message that arrives within d.
func (c *Client) Collect(d time.Duration) []Received {
	var out []Received
	deadline := time.After(d)
	for {
		select {
		case m, ok := <-c.msgs:
			if !ok {
				return out
			}
			out = append(out, m)
		case <-deadline:
			return out
		}
	}
}

// Flush pings the server and waits for the answer: everything the server sent before it has been read by then. It
// returns the messages that have arrived and were not taken, without waiting for more.
func (c *Client) Flush() []Received {
	c.h.T.Helper()
	c.SendControl([]byte{jamframe.ControlWire, jamframe.Ping})
	c.ControlReply()
	var out []Received
	for {
		select {
		case m, ok := <-c.msgs:
			if !ok {
				return out
			}
			out = append(out, m)
		default:
			return out
		}
	}
}

// Closed waits up to d for the server to close the connection, and reports whether it did.
func (c *Client) Closed(d time.Duration) bool {
	deadline := time.After(d)
	for {
		select {
		case _, ok := <-c.msgs:
			if !ok {
				return true
			}
		case <-deadline:
			return false
		}
	}
}

// Close ends the connection.
func (c *Client) Close() { c.conn.Close() }

// QueueKey is the queue key of a card as the client sends it in 44100.
func QueueKey(card uint64) jamcodec.Message {
	return jamcodec.Message{
		"+0x0":  jamcodec.Message{"+0x0": card, "+0x8": uint64(0), "+0x10": uint64(0), "+0x18": uint64(0)},
		"+0x20": 0, "+0x24": 15959616, "+0x28": 16025156,
	}
}

// LoginMessage is a login (21800) carrying the client's session key.
func (c *Client) LoginMessage() jamcodec.Message {
	c.h.T.Helper()
	value, err := c.h.Server.Schemas.Empty(jamgroups.OutConnect, lobby.LoginMessage)
	if err != nil {
		c.h.T.Fatal(err)
	}
	key := make([]any, len(c.SignIn.SessionKey))
	for i, b := range c.SignIn.SessionKey {
		key[i] = uint64(b)
	}
	value["+0xB8"].(jamcodec.Message)["+0x20"] = key
	return value
}

// LoginPatched is Login for a game that has, or has not, the change of the install add-on.
func (h *Harness) LoginPatched(account string, patched bool) *Client {
	h.T.Helper()
	signIn, err := h.SignInPatched(account, patched)
	if err != nil {
		h.T.Fatal(err)
	}
	c := h.DialSignIn(signIn)
	c.Send(jamgroups.OutConnect, lobby.LoginMessage, c.LoginMessage())
	return c
}

// Login signs in as the account, dials a client and sends its login, without waiting for the answer.
func (h *Harness) Login(account string) *Client {
	h.T.Helper()
	c := h.DialAs(account)
	c.Send(jamgroups.OutConnect, lobby.LoginMessage, c.LoginMessage())
	return c
}
