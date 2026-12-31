// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package voice

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
)

const testKey = "a secret only the test knows"

func testConfig() Config {
	c := Config{Server: "https://voice.example.org/api2", Issuer: "openwatch-test", Domain: "vx.example.org", Key: testKey}
	if err := c.check(); err != nil {
		panic(err)
	}
	return c
}

var testNow = time.Unix(1_800_000_000, 0)

// decodeToken checks a token's header and signature and returns its claims.
func decodeToken(t *testing.T, key, token string) claims {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "e30" {
		t.Fatalf("token %q is not e30.<payload>.<signature>", token)
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(parts[0] + "." + parts[1]))
	if want := base64.RawURLEncoding.EncodeToString(mac.Sum(nil)); parts[2] != want {
		t.Fatalf("signature %s, want %s", parts[2], want)
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var c claims
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestATokenIsSignedWithTheKeyAndLivesTheConfiguredTime(t *testing.T) {
	s := NewSigner(testConfig(), func() time.Time { return testNow })
	from, to := s.UserURI(UserName(0x2A)), s.ChannelURI("p1")
	c := decodeToken(t, testKey, s.Token("join", from, to, ""))
	if c.Iss != "openwatch-test" || c.Vxa != "join" || c.Exp != testNow.Unix()+DefaultTokenSeconds {
		t.Fatalf("claims %+v", c)
	}
	if c.F != "sip:.openwatch-test.ow000000000000002a.@vx.example.org" {
		t.Fatalf("from %q", c.F)
	}
	if c.T != "sip:confctl-g-openwatch-test.p1@vx.example.org" {
		t.Fatalf("to %q", c.T)
	}
	login := decodeToken(t, testKey, s.Token("login", from, "", ""))
	if login.T != "" || login.Vxi == c.Vxi {
		t.Fatalf("login %+v after join %+v: a login has no channel, and every token its own number", login, c)
	}
}

func TestATokenOfAnotherKeyDoesNotVerify(t *testing.T) {
	s := NewSigner(testConfig(), nil)
	token := s.Token("login", s.UserURI("x"), "", "")
	parts := strings.Split(token, ".")
	mac := hmac.New(sha256.New, []byte("another key"))
	mac.Write([]byte(parts[0] + "." + parts[1]))
	if base64.RawURLEncoding.EncodeToString(mac.Sum(nil)) == parts[2] {
		t.Fatal("the signature does not depend on the key")
	}
}

func loadSchemas(t *testing.T) *jamcodec.Schemas {
	t.Helper()
	raw, err := os.ReadFile("../../data/schemas_174.json")
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := jamcodec.Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	return schemas
}

// The answers encode in the client's layouts of 51500 and 51501 and read back: the request's number, the account (or
// the channel's name), and {server, token, SIP address}, the token naming the same addresses.
func TestCredentialsFitTheClientsLayouts(t *testing.T) {
	schemas := loadSchemas(t)
	s := NewSigner(testConfig(), func() time.Time { return testNow })
	roundTrip := func(id uint32, value jamcodec.Message) jamcodec.Message {
		t.Helper()
		body, err := schemas.Encode(jamgroups.Voice, id, value)
		if err != nil {
			t.Fatal(err)
		}
		got, err := schemas.Decode(jamgroups.Voice, id, body, true)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	login := roundTrip(51500, s.LoginCredentials(0x1E085E54, 7, ""))
	account := jamcodec.MessageAt(login, "+0x80")
	if jamcodec.UintAt(login, "+0x78") != 7 || jamcodec.UintAt(account, "+0x0") != 0x1E085E54 ||
		jamcodec.UintAt(account, "+0x8") != 0x0100000000000000 {
		t.Fatalf("login answer %v", login)
	}
	creds := jamcodec.MessageAt(login, "+0x90")
	user := s.UserURI(UserName(0x1E085E54))
	if jamcodec.StringAt(creds, "+0x0") != "ow000000001e085e54" ||
		jamcodec.StringAt(creds, "+0x50") != testConfig().Server {
		t.Fatalf("login credentials %v", creds)
	}
	if c := decodeToken(t, testKey, jamcodec.StringAt(creds, "+0x28")); c.Vxa != "login" || c.F != user || c.T != "" {
		t.Fatalf("login token %+v", c)
	}

	join := roundTrip(51501, s.ChannelCredentials(0x1E085E54, 9, "party-1", ""))
	if jamcodec.UintAt(join, "+0x78") != 9 || jamcodec.StringAt(join, "+0x80") != "party-1" {
		t.Fatalf("channel answer %v", join)
	}
	creds = jamcodec.MessageAt(join, "+0xA8")
	channel := s.ChannelURI("party-1")
	if jamcodec.StringAt(creds, "+0x0") != testConfig().Server || jamcodec.StringAt(creds, "+0x50") != channel {
		t.Fatalf("channel credentials %v", creds)
	}
	if c := decodeToken(t, testKey, jamcodec.StringAt(creds, "+0x28")); c.Vxa != "join" || c.F != user || c.T != channel {
		t.Fatalf("join token %+v", c)
	}
}

func TestAChannelNameVivoxRefusesBecomesAHash(t *testing.T) {
	if got := ChannelName("Party_1.a-b"); got != "Party_1.a-b" {
		t.Fatalf("a plain name became %q", got)
	}
	for _, name := range []string{"", "two words", "sip:x@y", strings.Repeat("a", 65)} {
		got := ChannelName(name)
		if len(got) != 33 || got[0] != 'h' || got != ChannelName(name) {
			t.Fatalf("%q became %q", name, got)
		}
	}
	if ChannelName("a b") == ChannelName("a c") {
		t.Fatal("two names share a channel")
	}
}

func writeConfig(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "voice.json")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func noEnv(string) string { return "" }

func TestNoFileIsNoVoice(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "voice.json"), noEnv)
	if c != nil || err != nil {
		t.Fatalf("%v, %v", c, err)
	}
}

func TestTheKeyComesFromTheEnvironmentFirst(t *testing.T) {
	path := writeConfig(t, `{"server":"https://Voice.Example.org/api2","issuer":"iss","domain":"vx.example.org","key":"file",
		"allow_names":["media.example.org","voice.example.org."],"allow_networks":["203.0.113.0/24","2001:db8::/48"]}`)
	c, err := Load(path, func(name string) string {
		if name == KeyVariable {
			return "env"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.Key != "env" || c.TokenSeconds != DefaultTokenSeconds {
		t.Fatalf("key %q, token seconds %d", c.Key, c.TokenSeconds)
	}
	if names := strings.Join(c.Names(), " "); names != "voice.example.org media.example.org" {
		t.Fatalf("names %q", names)
	}
	nets, err := c.Networks()
	if err != nil || len(nets) != 2 || nets[0].String() != "203.0.113.0/24" {
		t.Fatalf("networks %v, %v", nets, err)
	}
}

func TestBadSettingsAreRefused(t *testing.T) {
	good := `"server":"https://voice.example.org","issuer":"iss","domain":"vx.example.org","key":"k"`
	cases := map[string]string{
		"no key":            `{"server":"https://voice.example.org","issuer":"iss","domain":"vx.example.org"}`,
		"http":              `{"server":"http://voice.example.org","issuer":"iss","domain":"vx.example.org","key":"k"}`,
		"issuer":            `{"server":"https://voice.example.org","issuer":"is s","domain":"vx.example.org","key":"k"}`,
		"wide network":      `{` + good + `,"allow_networks":["10.0.0.0/7"]}`,
		"loopback network":  `{` + good + `,"allow_networks":["127.0.0.0/8"]}`,
		"self-test network": `{` + good + `,"allow_networks":["192.0.2.0/24"]}`,
		"mapped network":    `{` + good + `,"allow_networks":["::ffff:203.0.113.0/120"]}`,
		"not a network":     `{` + good + `,"allow_networks":["203.0.113.5"]}`,
		"name":              `{` + good + `,"allow_names":["a..b"]}`,
		"token seconds":     `{` + good + `,"token_seconds":7200}`,
		"not json":          `{`,
	}
	for name, text := range cases {
		if c, err := Load(writeConfig(t, text), noEnv); err == nil {
			t.Errorf("%s: taken as %+v", name, c)
		}
	}
	if _, err := Load(writeConfig(t, `{`+good+`}`), noEnv); err != nil {
		t.Fatalf("the good settings: %v", err)
	}
}

// The name of a chat channel's voice channel is the one the 1.74 client asked for (2026-11-07), whatever kind of number
// the message holds; the party's chat and the team's of one id are two channels.
func TestAChatChannelsVoiceNameIsTheClientsOwn(t *testing.T) {
	for _, id := range []jamcodec.Message{
		jamcodec.ID16Hi(0x6383B31BD42609A6, 0x45391457A91EBF21),
		{"+0x0": json.Number("7170771963808713126"), "+0x8": int64(0x45391457A91EBF21)},
	} {
		if got := ChatChannelName(jamcodec.Message{"+0x0": id, "+0x10": 5, "+0x14": uint64(0)}); got != "iR91ZbcRCXPLOUmEIo3m+Q==" {
			t.Fatalf("the team chat of %v is %q", id, got)
		}
	}
	id := jamcodec.ID16Hi(0x6383B31BD42609A6, 0x45391457A91EBF21)
	team, party := ChatChannelName(jamcodec.Message{"+0x0": id, "+0x10": 5, "+0x14": 0}), ChatChannelName(jamcodec.Message{"+0x0": id, "+0x10": 4, "+0x14": 0})
	if team == party || team == ChatChannelName(jamcodec.Message{"+0x0": id, "+0x10": 5, "+0x14": 1}) {
		t.Fatal("two chat channels share a voice channel")
	}
}

// A voice channel's number is the one the 1.74 client reported for it (2026-11-08), never negative as an int32.
func TestAVoiceChannelsNumberIsTheClientsOwn(t *testing.T) {
	if got := ChannelNumber("dkASd9dch/bbWdTAnO4bjw=="); got != 419504047 {
		t.Fatalf("got %d", got)
	}
	for _, name := range []string{"", "iR91ZbcRCXPLOUmEIo3m+Q==", strings.Repeat("x", 300)} {
		if ChannelNumber(name) > 0x7FFFFFFF {
			t.Fatalf("%q has the top bit set", name)
		}
	}
}

// A file without a provider but with a server is the Vivox cloud's, as before there was a choice; one with neither,
// or another provider, is refused.
func TestAFileWithoutAProviderIsTheVivoxCloud(t *testing.T) {
	c, err := Load(writeConfig(t, `{"server":"https://voice.example.org/api2","issuer":"iss","domain":"vx.example.org","key":"k"}`), noEnv)
	if err != nil || c.Provider != ProviderVivox || c.Builtin() || c.Server != "https://voice.example.org/api2" {
		t.Fatalf("%+v, %v", c, err)
	}
	if _, err := Load(writeConfig(t, `{"provider":"vivox","server":"https://voice.example.org","issuer":"iss","domain":"vx.example.org","key":"k"}`), noEnv); err != nil {
		t.Fatalf("vivox by name: %v", err)
	}
	for name, text := range map[string]string{
		"neither":          `{"issuer":"iss","domain":"vx.example.org","key":"k"}`,
		"another provider": `{"provider":"other","server":"https://voice.example.org","issuer":"iss","domain":"vx.example.org","key":"k"}`,
	} {
		if c, err := Load(writeConfig(t, text), noEnv); err == nil {
			t.Errorf("%s: taken as %+v", name, c)
		}
	}
}

// The built-in server's settings: the defaults, a key made once into voice.key with mode 0600 and read again on the
// next start, the API base made from the lobby's host or the public host, and the key in no error.
func TestTheBuiltinServerMakesItsKeyOnce(t *testing.T) {
	path := writeConfig(t, `{"provider":"builtin"}`)
	t.Setenv(KeyVariable, "") // the Vivox key's variable does not reach the built-in server
	c, err := Load(path, func(string) string { return "a key from the environment" })
	if err != nil {
		t.Fatal(err)
	}
	if !c.Builtin() || c.Issuer != BuiltinIssuer || c.Domain != BuiltinDomain || c.XMPPPort != 5222 || c.HTTPPort != 13729 ||
		c.MediaPorts != [2]int{3850, 4105} || c.CallsPerAddress != 24 || c.TokenSeconds != DefaultTokenSeconds {
		t.Fatalf("defaults %+v", c)
	}
	keyPath := filepath.Join(filepath.Dir(path), KeyFile)
	if c.KeyPath != keyPath || len(c.Key) < 40 || c.Key == "a key from the environment" {
		t.Fatalf("key at %q, %d characters", c.KeyPath, len(c.Key))
	}
	st, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode %v", st.Mode().Perm())
	}
	again, err := Load(path, noEnv)
	if err != nil || again.Key != c.Key {
		t.Fatal("the second start made another key")
	}
	if runtime.GOOS != "windows" {
		os.Chmod(keyPath, 0o644)
		if _, err := Load(path, noEnv); err == nil || strings.Contains(err.Error(), c.Key) {
			t.Fatalf("a key readable by others: %v", err)
		}
		os.Chmod(keyPath, 0o600)
	}
	if err := os.WriteFile(keyPath, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, noEnv); err == nil {
		t.Fatal("a short key was taken")
	}

	c.UseHost("192.0.2.10")
	if c.Server != "http://192.0.2.10:13729/api2" {
		t.Fatalf("API base %q", c.Server)
	}
	named, err := Load(writeConfig(t, `{"provider":"builtin","public_host":"Voice.Example.org.","http_port":8080,
		"xmpp_port":5223,"media_ports":[4000,4999],"calls_per_address":4,"issuer":"my-server","domain":"vx.example.org"}`), noEnv)
	if err != nil {
		t.Fatal(err)
	}
	named.UseHost("192.0.2.10")
	if named.Server != "http://voice.example.org:8080/api2" || named.Issuer != "my-server" || named.MediaPorts != [2]int{4000, 4999} || named.CallsPerAddress != 4 {
		t.Fatalf("%+v", named)
	}
	if names := named.Names(); !slices.Equal(names, []string{"voice.example.org"}) {
		t.Fatalf("names %v", names)
	}
	if names := c.Names(); len(names) != 0 {
		t.Fatalf("an address is no name: %v", names)
	}
}

// A single media port is refused with a word of the range the server takes.
func TestOneMediaPortNamesMediaPorts(t *testing.T) {
	_, err := Load(writeConfig(t, `{"provider":"builtin","media_port":3850}`), noEnv)
	if err == nil || !strings.Contains(err.Error(), "media_ports (default [3850, 4105])") {
		t.Fatalf("%v", err)
	}
}

func TestBadBuiltinSettingsAreRefused(t *testing.T) {
	for name, text := range map[string]string{
		"a Vivox key":     `{"provider":"builtin","key":"k"}`,
		"a Vivox server":  `{"provider":"builtin","server":"https://voice.example.org"}`,
		"loopback host":   `{"provider":"builtin","public_host":"127.0.0.1"}`,
		"IPv6 host":       `{"provider":"builtin","public_host":"2001:db8::1"}`,
		"bad host":        `{"provider":"builtin","public_host":"a b"}`,
		"one port":        `{"provider":"builtin","xmpp_port":13729}`,
		"port":            `{"provider":"builtin","http_port":70000}`,
		"one media port":  `{"provider":"builtin","media_port":3850}`,
		"backwards range": `{"provider":"builtin","media_ports":[3869,3850]}`,
		"wide range":      `{"provider":"builtin","media_ports":[1024,6000]}`,
		"media port":      `{"provider":"builtin","media_ports":[3850,70000]}`,
		"calls":           `{"provider":"builtin","calls_per_address":-1}`,
		"many calls":      `{"provider":"builtin","calls_per_address":5000}`,
		"issuer":          `{"provider":"builtin","issuer":"is s"}`,
	} {
		path := writeConfig(t, text)
		if c, err := Load(path, noEnv); err == nil {
			t.Errorf("%s: taken as %+v", name, c)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(path), KeyFile)); err == nil {
			t.Errorf("%s: a key was made for refused settings", name)
		}
	}
	// A game that joins reads the network part only: no key is made or needed.
	path := writeConfig(t, `{"provider":"builtin","public_host":"voice.example.org"}`)
	c, err := LoadNetwork(path)
	if err != nil || c.Key != "" || c.PublicHost != "voice.example.org" {
		t.Fatalf("%+v, %v", c, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), KeyFile)); err == nil {
		t.Fatal("LoadNetwork made a key")
	}
}

// What the lobby does under its lock to answer a 51400 and a 51401: sign a token and make the answer.
func BenchmarkLoginCredentials(b *testing.B) {
	s := NewSigner(testConfig(), nil)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		s.LoginCredentials(0x2A, 1, "")
	}
}

func BenchmarkChannelCredentials(b *testing.B) {
	s := NewSigner(testConfig(), nil)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		s.ChannelCredentials(0x2A, 1, "iR91ZbcRCXPLOUmEIo3m+Q==", "")
	}
}

// A hosted built-in server without a public host sends each player to the host it dialed for sign-in: the API base of
// both answers and the login token's h; a player who dialed none, or a host that is not an IPv4 address to send it to, gets
// Server, and so does every player of a server that is not Dialed.
func TestASignerSendsEachPlayerToTheHostItDialed(t *testing.T) {
	cfg := testConfig()
	cfg.HTTPPort, cfg.Dialed = 13729, true
	s := NewSigner(cfg, func() time.Time { return testNow })
	login := jamcodec.MessageAt(s.LoginCredentials(0x2A, 1, "198.51.100.4"), "+0x90")
	if got := jamcodec.StringAt(login, "+0x50"); got != "http://198.51.100.4:13729/api2" {
		t.Fatalf("login server %q", got)
	}
	if c := decodeToken(t, testKey, jamcodec.StringAt(login, "+0x28")); c.H != "198.51.100.4" {
		t.Fatalf("login token %+v", c)
	}
	join := jamcodec.MessageAt(s.ChannelCredentials(0x2A, 2, "party-1", "203.0.113.9"), "+0xA8")
	if got := jamcodec.StringAt(join, "+0x0"); got != "http://203.0.113.9:13729/api2" {
		t.Fatalf("join server %q", got)
	}
	if c := decodeToken(t, testKey, jamcodec.StringAt(join, "+0x28")); c.H != "" {
		t.Fatalf("a join token names a host: %+v", c)
	}
	for _, dialed := range []string{"", "friend.example.org", "0.0.0.0"} {
		if got := jamcodec.StringAt(jamcodec.MessageAt(s.LoginCredentials(0x2A, 3, dialed), "+0x90"), "+0x50"); got != cfg.Server {
			t.Fatalf("dialed %q: login server %q", dialed, got)
		}
	}
	cfg.Dialed = false
	plain := NewSigner(cfg, func() time.Time { return testNow })
	login = jamcodec.MessageAt(plain.LoginCredentials(0x2A, 4, "198.51.100.4"), "+0x90")
	if jamcodec.StringAt(login, "+0x50") != cfg.Server || decodeToken(t, testKey, jamcodec.StringAt(login, "+0x28")).H != "" {
		t.Fatalf("a signer that is not Dialed sent %v", login)
	}
}
