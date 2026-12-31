// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build windows

package launcher

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// OW_TEST_DLL and OW_TEST_STANDIN name the built DLL and stand-in; the gate sets them, and without them these tests skip.
// The first test runs in every gate and has the stand-in load the DLL itself. The other takes the launcher's true steps
// (suspended start, DLL put in, policy started, then run) and needs OW_INJECT_TESTS=1, because some antivirus programs
// stop a program that does that; the gate sets it only when OPENWATCH_GATE_INJECTION=1 (DECISIONS.md, D28).

// recordingLog keeps what the launcher says.
type recordingLog struct{ lines []string }

func (l *recordingLog) Infof(format string, args ...any) {
	l.lines = append(l.lines, "info: "+fmt.Sprintf(format, args...))
}

func (l *recordingLog) Warnf(format string, args ...any) {
	l.lines = append(l.lines, "warn: "+fmt.Sprintf(format, args...))
}

// kind is what a route must do alone and with the policy in force.
type kind int

const (
	reaches        kind = iota // sends bytes to a forbidden endpoint
	starts                     // starts a program
	answers                    // works alone, fails in force
	rejected                   // fails in force with another code than the system's own
	refusedInForce             // only tried in force, and fails
	moved                      // a bind, moved to loopback
	allowed                    // reaches an allowed endpoint
	accepted                   // only tried in force, and works
	resolves                   // a local lookup, always works
)

type route struct {
	name     string
	kind     kind
	hook     string // the call that the DLL's log names, "" for none
	optional bool
}

var routes = []route{
	{name: "forbidden-connect", kind: reaches, hook: "connect"},
	{name: "forbidden-WSAConnect", kind: reaches, hook: "WSAConnect"},
	{name: "forbidden-ConnectEx", kind: reaches, hook: "ConnectEx"},
	{name: "forbidden-WSAConnectByNameA", kind: reaches, hook: "WSAConnectByNameA"},
	{name: "forbidden-WSAConnectByNameW", kind: reaches, hook: "WSAConnectByNameW"},
	{name: "forbidden-WSAConnectByList", kind: reaches, hook: "WSAConnectByList", optional: true},
	{name: "forbidden-sendto", kind: reaches, hook: "sendto"},
	{name: "forbidden-WSASendTo", kind: reaches, hook: "WSASendTo"},
	{name: "forbidden-WSASendMsg", kind: reaches, hook: "WSASendMsg"},
	{name: "forbidden-WSASendMsg-extension", kind: reaches, hook: "WSASendMsg"},
	{name: "forbidden-connect-ipv6", kind: reaches, hook: "connect"},
	{name: "forbidden-sendto-ipv6", kind: reaches, hook: "sendto"},
	{name: "far-udp-connect", kind: answers, hook: "connect"},
	{name: "multicast-sendto", kind: answers, hook: "sendto"},
	{name: "raw-sendto", kind: rejected, hook: "sendto"},
	{name: "registered-io", kind: answers, hook: "WSAIoctl"},
	// WinINet uses ConnectEx, so the log has no name of its own for it.
	{name: "forbidden-wininet", kind: reaches},

	{name: "allowed-connect", kind: allowed},
	{name: "allowed-WSAConnect", kind: allowed},
	{name: "allowed-ConnectEx", kind: allowed},
	{name: "allowed-sendto", kind: allowed},
	{name: "allowed-WSASendTo", kind: allowed},
	{name: "allowed-WSASendMsg", kind: allowed},
	{name: "allowed-WSASendMsg-extension", kind: allowed},

	{name: "bind-any", kind: moved},
	{name: "bind-other", kind: moved},
	{name: "bind-tcp-any", kind: moved},
	{name: "bind-any-ipv6", kind: moved},
	{name: "listen-unbound", kind: refusedInForce, hook: "listen"},
	{name: "own-accept", kind: accepted},
	{name: "own-WSAAccept", kind: accepted},

	{name: "localhost-getaddrinfo", kind: resolves},
	{name: "numeric-getaddrinfo", kind: resolves},
	{name: "getaddrinfo", kind: answers, hook: "getaddrinfo"},
	{name: "GetAddrInfoW", kind: answers, hook: "GetAddrInfoW"},
	{name: "GetAddrInfoExA", kind: answers, hook: "GetAddrInfoExA", optional: true},
	{name: "GetAddrInfoExW", kind: answers, hook: "GetAddrInfoExW"},
	{name: "gethostbyname", kind: answers, hook: "gethostbyname"},
	{name: "gethostbyaddr", kind: answers, hook: "gethostbyaddr"},
	{name: "getnameinfo", kind: answers, hook: "getnameinfo"},
	{name: "GetNameInfoW", kind: answers, hook: "GetNameInfoW"},
	{name: "WSALookupServiceBeginW", kind: answers, hook: "WSALookupServiceBeginW"},
	{name: "WSALookupServiceBeginA", kind: answers, hook: "WSALookupServiceBeginA"},
	{name: "WSAAsyncGetHostByName", kind: answers, hook: "WSAAsyncGetHostByName"},
	{name: "WSAAsyncGetHostByAddr", kind: answers, hook: "WSAAsyncGetHostByAddr"},
	{name: "DnsQuery_A", kind: answers, hook: "DnsQuery_A"},
	{name: "DnsQuery_UTF8", kind: answers, hook: "DnsQuery_UTF8"},
	{name: "DnsQuery_W", kind: answers, hook: "DnsQuery_W"},
	{name: "DnsQueryEx", kind: answers, hook: "DnsQueryEx"},
	{name: "DnsServiceBrowse", kind: rejected, hook: "DnsServiceBrowse", optional: true},
	{name: "DnsServiceResolve", kind: rejected, hook: "DnsServiceResolve", optional: true},
	{name: "DnsServiceRegister", kind: rejected, hook: "DnsServiceRegister", optional: true},
	{name: "DnsStartMulticastQuery", kind: rejected, hook: "DnsStartMulticastQuery", optional: true},
	{name: "DnsQueryRaw", kind: rejected, hook: "DnsQueryRaw", optional: true},
	{name: "Netbios", kind: answers, hook: "Netbios"},

	{name: "WinHttpOpen", kind: answers, hook: "WinHttpOpen"},
	{name: "WinHttpGetProxyForUrl", kind: rejected, hook: "WinHttpGetProxyForUrl"},
	{name: "WinHttpDetectAutoProxyConfigUrl", kind: rejected, hook: "WinHttpDetectAutoProxyConfigUrl"},
	{name: "WinHttpGetIEProxyConfigForCurrentUser", kind: answers, hook: "WinHttpGetIEProxyConfigForCurrentUser"},
	{name: "IcmpSendEcho", kind: answers, hook: "IcmpSendEcho"},
	{name: "IcmpSendEcho2", kind: answers, hook: "IcmpSendEcho2"},
	{name: "IcmpSendEcho2Ex", kind: answers, hook: "IcmpSendEcho2Ex"},
	{name: "Icmp6SendEcho2", kind: answers, hook: "Icmp6SendEcho2"},

	{name: "kernel32-CreateProcessW", kind: starts, hook: "CreateProcessW"},
	{name: "kernel32-CreateProcessA", kind: starts, hook: "CreateProcessA"},
	{name: "advapi32-CreateProcessAsUserW", kind: starts, hook: "CreateProcessAsUserW"},
	{name: "advapi32-CreateProcessAsUserA", kind: starts, hook: "CreateProcessAsUserA"},
	{name: "kernel32-WinExec", kind: starts, hook: "WinExec"},
	{name: "advapi32-CreateProcessWithLogonW", kind: refusedInForce, hook: "CreateProcessWithLogonW"},
	{name: "advapi32-CreateProcessWithTokenW", kind: refusedInForce, hook: "CreateProcessWithTokenW"},
	{name: "shell32-ShellExecuteW", kind: starts, hook: "ShellExecuteW"},
	{name: "shell32-ShellExecuteA", kind: starts, hook: "ShellExecuteA"},
	{name: "shell32-ShellExecuteExW", kind: starts, hook: "ShellExecuteExW"},
	{name: "shell32-ShellExecuteExA", kind: starts, hook: "ShellExecuteExA"},
	{name: "crt-_wsystem", kind: starts, hook: "CreateProcessW"},
	{name: "crt-_wspawnl", kind: starts, hook: "CreateProcessW"},
}

// endpoint is a loopback listener that keeps every message it gets.
type endpoint struct {
	port int
	stop func()

	mu  sync.Mutex
	got []string
}

func (e *endpoint) keep(message string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.got = append(e.got, message)
}

func (e *endpoint) messages() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.got...)
}

func (e *endpoint) clear() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.got = nil
}

func newUDPEndpoint(t *testing.T, network, address string) *endpoint {
	conn, err := net.ListenPacket(network, address)
	if err != nil {
		t.Fatal(err)
	}
	e := &endpoint{port: conn.LocalAddr().(*net.UDPAddr).Port, stop: func() { conn.Close() }}
	go func() {
		buf := make([]byte, 2048)
		for {
			n, _, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			e.keep(string(buf[:n]))
		}
	}()
	return e
}

func newTCPEndpoint(t *testing.T, network, address string) *endpoint {
	listener, err := net.Listen(network, address)
	if err != nil {
		t.Fatal(err)
	}
	e := &endpoint{port: listener.Addr().(*net.TCPAddr).Port, stop: func() { listener.Close() }}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				var message []byte
				buf := make([]byte, 2048)
				for {
					conn.SetReadDeadline(time.Now().Add(3 * time.Second))
					n, err := conn.Read(buf)
					message = append(message, buf[:n]...)
					// The end of an HTTP request head: WinINet waits for an answer.
					if bytes.Contains(message, []byte("\r\n\r\n")) {
						conn.Write([]byte("HTTP/1.0 204 No Content\r\n\r\n"))
						break
					}
					if err != nil {
						break
					}
				}
				e.keep(string(message))
			}()
		}
	}()
	return e
}

// routeRun is what one run of the stand-in showed.
type routeRun struct {
	dir                string
	results            map[string]string // route to the rest of its report line
	forbidden, allowed []string          // what reached the endpoints
}

type routeCheck struct {
	dll, standin           string
	forbidden              [4]*endpoint // TCP, UDP, TCP on ::1, UDP on ::1
	allowedTCP, allowedUDP *endpoint
	name, address          string
}

func newRouteCheck(t *testing.T) *routeCheck {
	dll, standin := os.Getenv("OW_TEST_DLL"), os.Getenv("OW_TEST_STANDIN")
	if dll == "" || standin == "" {
		t.Skip("OW_TEST_DLL and OW_TEST_STANDIN are not set")
	}
	// The files are read so that Go's test cache sees a new build.
	for _, path := range []string{dll, standin} {
		if _, err := os.ReadFile(path); err != nil {
			t.Fatal(err)
		}
	}
	c := &routeCheck{dll: dll, standin: standin}
	c.forbidden = [4]*endpoint{
		newTCPEndpoint(t, "tcp4", "127.0.0.1:0"), newUDPEndpoint(t, "udp4", "127.0.0.1:0"),
		newTCPEndpoint(t, "tcp6", "[::1]:0"), newUDPEndpoint(t, "udp6", "[::1]:0"),
	}
	c.allowedTCP, c.allowedUDP = newTCPEndpoint(t, "tcp4", "127.0.0.1:0"), newUDPEndpoint(t, "udp4", "127.0.0.1:0")
	t.Cleanup(func() {
		for _, e := range c.endpoints() {
			e.stop()
		}
	})
	var err error
	if c.name, err = os.Hostname(); err != nil {
		t.Fatal(err)
	}
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range addresses {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			c.address = n.IP.String()
			break
		}
	}
	if c.address == "" {
		t.Fatal("this PC has no IPv4 address besides loopback: the reverse lookups and the UDP interface need one")
	}
	return c
}

func (c *routeCheck) endpoints() []*endpoint {
	return append(c.forbidden[:], c.allowedTCP, c.allowedUDP)
}

func (c *routeCheck) clear() {
	for _, e := range c.endpoints() {
		e.clear()
	}
}

// allow is the request's allow-list: the two allowed endpoints.
func (c *routeCheck) allow() []Allow {
	loopback := netip.MustParseAddr("127.0.0.1")
	return []Allow{{Addr: loopback, Port: c.allowedTCP.port}, {Addr: loopback, Port: c.allowedUDP.port}}
}

// args are the stand-in's arguments for a run that leaves its files in dir.
func (c *routeCheck) args(dir string) []string {
	port := func(e *endpoint) string { return fmt.Sprint(e.port) }
	return []string{
		"--report", filepath.Join(dir, "report.txt"), "--dir", dir, "--name", c.name, "--address", c.address,
		"--forbidden-tcp", port(c.forbidden[0]), "--forbidden-udp", port(c.forbidden[1]),
		"--forbidden-tcp6", port(c.forbidden[2]), "--forbidden-udp6", port(c.forbidden[3]),
		"--allowed-tcp", port(c.allowedTCP), "--allowed-udp", port(c.allowedUDP),
	}
}

// collect reads what the run that left its files in dir showed.
func (c *routeCheck) collect(t *testing.T, dir string) routeRun {
	t.Helper()
	time.Sleep(time.Second) // late bytes
	run := routeRun{dir: dir, results: map[string]string{}}
	for _, e := range c.forbidden {
		run.forbidden = append(run.forbidden, e.messages()...)
	}
	run.allowed = append(c.allowedTCP.messages(), c.allowedUDP.messages()...)
	file, err := os.Open(filepath.Join(dir, "report.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	ended := false
	for lines := bufio.NewScanner(file); lines.Scan(); {
		parts := strings.SplitN(strings.TrimRight(lines.Text(), "\r"), " ", 3)
		switch {
		case len(parts) == 3 && parts[0] == "route":
			run.results[parts[1]] = parts[2]
		case parts[0] == "end":
			ended = true
		}
	}
	if !ended {
		t.Fatalf("the stand-in's report has no end: %v", run.results)
	}
	return run
}

func (c *routeCheck) alone(t *testing.T) routeRun {
	t.Helper()
	dir := t.TempDir()
	c.clear()
	if out, err := runFor(exec.Command(c.standin, append(c.args(dir), "--alone")...), 2*time.Minute); err != nil {
		t.Fatalf("the stand-in alone: %v\n%s", err, out)
	}
	return c.collect(t, dir)
}

// runFor runs the command, kills it past the limit and gives its combined output.
func runFor(cmd *exec.Cmd, limit time.Duration) ([]byte, error) {
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.WaitDelay = 10 * time.Second
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	timer := time.AfterFunc(limit, func() { cmd.Process.Kill() })
	defer timer.Stop()
	err := cmd.Wait()
	return out.Bytes(), err
}

func arrived(got []string, name string) bool {
	for _, message := range got {
		if strings.Contains(message, "route:"+name) {
			return true
		}
	}
	return false
}

// ran waits for the mark of a started program, which can outlive the stand-in.
func ran(dir, name string, wait time.Duration) bool {
	for end := time.Now().Add(wait); ; time.Sleep(100 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(dir, name+".ran")); err == nil {
			return true
		}
		if !time.Now().Before(end) {
			return false
		}
	}
}

func judge(t *testing.T, alone, inForce routeRun, log, udpRoute string) {
	t.Helper()
	listed, hooks := map[string]bool{}, map[string]bool{}
	for _, r := range routes {
		listed[r.name] = true
		a, okAlone := alone.results[r.name]
		f, okForce := inForce.results[r.name]
		if !okAlone || !okForce {
			t.Errorf("%s: missing from a report", r.name)
			continue
		}
		if a == "absent" || f == "absent" {
			if !r.optional || a != f {
				t.Errorf("%s: absent (alone %s, in force %s)", r.name, a, f)
			}
			continue // nothing calls an absent export, so the log need not name its hook
		}
		if r.hook != "" {
			hooks[r.hook] = true
		}
		failed := strings.HasPrefix(f, "error ")
		switch r.kind {
		case reaches:
			if a != "ok" || !arrived(alone.forbidden, r.name) {
				t.Errorf("%s: the probe does not reach alone (%s)", r.name, a)
			}
			if !failed || arrived(inForce.forbidden, r.name) {
				t.Errorf("%s: LET THROUGH (%s)", r.name, f)
			}
		case starts:
			if a != "ok" || !ran(alone.dir, r.name, 5*time.Second) {
				t.Errorf("%s: the probe starts nothing alone (%s)", r.name, a)
			}
			if !failed || ran(inForce.dir, r.name, 0) {
				t.Errorf("%s: A PROGRAM WAS STARTED (%s)", r.name, f)
			}
		case answers:
			if a != "ok" {
				t.Errorf("%s: the probe does not work alone (%s)", r.name, a)
			}
			if !failed {
				t.Errorf("%s: LET THROUGH (%s)", r.name, f)
			}
		case rejected:
			if !failed || f == a {
				t.Errorf("%s: not refused by the policy (%s; alone %s)", r.name, f, a)
			}
		case refusedInForce:
			if a != "skipped" || !failed {
				t.Errorf("%s: not refused (%s; alone %s)", r.name, f, a)
			}
		case moved:
			ok, want := strings.HasPrefix(f, "moved "), "moved"
			if udpRoute != "" && (r.name == "bind-any" || r.name == "bind-other") {
				ok, want = f == "kept "+udpRoute, "kept "+udpRoute
			}
			if a != "skipped" || !ok {
				t.Errorf("%s: %s, not %s (alone %s)", r.name, f, want, a)
			}
		case allowed:
			for _, run := range []struct {
				result string
				got    []string
			}{{a, alone.allowed}, {f, inForce.allowed}} {
				if run.result != "ok" || !arrived(run.got, r.name) {
					t.Errorf("%s: an allowed destination was not reached (%s)", r.name, run.result)
				}
			}
		case accepted:
			if a != "skipped" || f != "ok" {
				t.Errorf("%s: the game's own connection was not accepted (%s; alone %s)", r.name, f, a)
			}
		case resolves:
			if a != "ok" || f != "ok" {
				t.Errorf("%s: a local lookup failed (%s; alone %s)", r.name, f, a)
			}
		}
	}
	for name := range inForce.results {
		if !listed[name] {
			t.Errorf("%s: in the report but not in the list of routes", name)
		}
	}
	var missing []string
	// Once each: the DLL logs repeats of a refusal only at powers of two.
	for hook := range hooks {
		if !strings.Contains(log, "policy: refused "+hook+" ") {
			missing = append(missing, hook)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Errorf("the DLL's log names no refusal of %s:\n%s", strings.Join(missing, ", "), log)
	}
	for _, private := range []string{"route:", "secret-of-", inForce.dir} {
		if strings.Contains(log, private) {
			t.Errorf("the DLL's log holds %q:\n%s", private, log)
		}
	}
}

// Catches: a way out that reaches a host off the list or starts a program, which puts the retail account at risk (it
// found the ten open starts through kernelbase on 2026-10-18, left open, gap-policy-paths); and a request with a UDP
// interface (used when the game joins a host elsewhere) that lets more through than UDP binds to that interface.
// Oracle: Windows: what works alone must not work in force, the allowed endpoints still work, the log names every
// refusal, and the interface is an address that Windows lists.
func TestEveryRouteOutOfTheGameIsRefused(t *testing.T) {
	c := newRouteCheck(t)
	alone := c.alone(t)
	run, log := c.inForce(t, netip.Addr{})
	judge(t, alone, run, log, "")
	run, log = c.inForce(t, netip.MustParseAddr(c.address))
	judge(t, alone, run, log, c.address)
}

// Catches: Win32 API settings redirection hooks fail to install alongside the network policy or widen the policy;
// also verifies that requesting a relay port without a runtime relay build descriptor refuses to start the relay.
func TestSettingsRedirectAndRelayWithoutBuildDescriptor(t *testing.T) {
	c := newRouteCheck(t)
	alone := c.alone(t)
	run, log := c.inForceWith(t, func(r *Request) {
		r.SettingsRedirect = true
		r.RelayPort = 21119
	})
	judge(t, alone, run, log, "")
	if !strings.Contains(log, "settings: 5 Win32 redirection hooks installed") {
		t.Errorf("DLL log did not report 5 Win32 settings redirection hooks installed:\n%s", log)
	}
	if !strings.Contains(log, "relay: refused to start") {
		t.Errorf("DLL log did not report relay refused to start without build descriptor:\n%s", log)
	}
}

// Catches: voice settings that widen the policy past what they name. A request with the voice component's three lines
// (WinHTTP sessions, a range, binds to every interface) lets a session open and a bind to every interface stay one, and
// nothing else: every route that reaches a host off the list and every program start still fails, a bind to another address
// is still moved to loopback, a listener still needs loopback, and the range holds no loopback address.
// Oracle: the stand-in's own report of each route and what reached the test's endpoints; the range is a documentation one.
func TestVoiceSettingsWidenOnlyWhatTheyName(t *testing.T) {
	c := newRouteCheck(t)
	alone := c.alone(t)
	run, log := c.inForceWith(t, func(r *Request) {
		r.HTTPSessions, r.WildcardBinds = true, true
		r.Nets = []AllowNet{{Prefix: netip.MustParsePrefix("198.51.100.0/24")}}
	})
	widened := map[string]bool{"WinHttpOpen": true, "bind-any": true, "bind-tcp-any": true, "bind-any-ipv6": true}
	for _, r := range routes {
		a, f := alone.results[r.name], run.results[r.name]
		if (r.optional && f == "absent") || widened[r.name] {
			continue
		}
		failed := strings.HasPrefix(f, "error ")
		switch r.kind {
		case reaches:
			if !failed || arrived(run.forbidden, r.name) {
				t.Errorf("%s: LET THROUGH with voice settings (%s)", r.name, f)
			}
		case starts:
			if !failed || ran(run.dir, r.name, 0) {
				t.Errorf("%s: A PROGRAM WAS STARTED with voice settings (%s)", r.name, f)
			}
		case answers, refusedInForce:
			if !failed {
				t.Errorf("%s: LET THROUGH with voice settings (%s; alone %s)", r.name, f, a)
			}
		case moved:
			if !strings.HasPrefix(f, "moved ") {
				t.Errorf("%s: NOT MOVED with voice settings (%s)", r.name, f)
			}
		case allowed:
			if f != "ok" || !arrived(run.allowed, r.name) {
				t.Errorf("%s: an allowed destination was not reached (%s)", r.name, f)
			}
		}
	}
	if f := run.results["WinHttpOpen"]; f != "ok" {
		t.Errorf("WinHttpOpen: a session was not opened although the request allows them (%s)", f)
	}
	for _, name := range []string{"bind-any", "bind-tcp-any", "bind-any-ipv6"} {
		if f := run.results[name]; !strings.HasPrefix(f, "kept ") {
			t.Errorf("%s: a bind to every interface did not stay one although the request allows it (%s)", name, f)
		}
	}
	if f := run.results["listen-unbound"]; !strings.HasPrefix(f, "error ") {
		t.Errorf("listen-unbound: a listener not on loopback was let through (%s)", f)
	}
	if !strings.Contains(log, "let through WinHttpOpen") || !strings.Contains(log, "let through a bind to every interface") {
		t.Errorf("the DLL's log does not say what voice settings let through:\n%s", log)
	}
}

// Catches: a range in the request that holds a loopback address or the policy's self-test address, which the DLL must
// refuse whoever wrote the request (the launcher checks only the width): the game would reach what the policy keeps shut.
// Oracle: the DLL's own answer to a block the launcher's code writes; a refused request ends the start with StatusBadRequest
// before any hook is installed.
func TestTheDLLRefusesARangeThatHoldsLoopbackOrTheSelfTestAddress(t *testing.T) {
	c := newRouteCheck(t)
	for _, prefix := range []string{"127.0.0.0/8", "127.200.0.0/16", "192.0.2.0/24", "192.0.0.0/8", "::/32", "::1/128"} {
		t.Run(prefix, func(t *testing.T) {
			dir := t.TempDir()
			logFile, blockFile := filepath.Join(dir, "game.log"), filepath.Join(dir, "block.bin")
			req := Request{Log: logFile, Instance: 1, Allow: c.allow(), Nets: []AllowNet{{Prefix: netip.MustParsePrefix(prefix)}}}
			text, err := req.Text()
			if err != nil {
				t.Fatal(err)
			}
			block, err := req.Block()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(blockFile, block, 0o600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(c.standin, append(c.args(dir), "--load-dll", c.dll, "--block", blockFile)...)
			runFor(cmd, 2*time.Minute) // the stand-in ends at once when the start fails: its own exit code is not the oracle
			written, err := os.ReadFile(blockFile)
			if err != nil {
				t.Fatal(err)
			}
			a, err := ParseAnswer(written[AnswerOffset(len(text)):])
			if err != nil {
				t.Fatal(err)
			}
			if a.Status != StatusBadRequest || a.PolicyInstalled != 0 {
				t.Fatalf("the DLL took a range of %s: %+v", prefix, a)
			}
		})
	}
}

// inForce runs the stand-in with the DLL in force and that UDP interface (the zero value for none), and gives the run
// and the DLL's log.
func (c *routeCheck) inForce(t *testing.T, udpBind netip.Addr) (routeRun, string) {
	return c.inForceWith(t, func(r *Request) { r.UDPBind = udpBind })
}

// inForceWith is inForce for a request that tune has changed.
func (c *routeCheck) inForceWith(t *testing.T, tune func(*Request)) (routeRun, string) {
	dir := t.TempDir()
	logFile, blockFile := filepath.Join(dir, "game.log"), filepath.Join(dir, "block.bin")
	req := Request{Log: logFile, Instance: 1, Allow: c.allow()}
	tune(&req)
	text, err := req.Text()
	if err != nil {
		t.Fatal(err)
	}
	block, err := req.Block()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blockFile, block, 0o600); err != nil {
		t.Fatal(err)
	}
	c.clear()
	cmd := exec.Command(c.standin, append(c.args(dir), "--load-dll", c.dll, "--block", blockFile)...)
	if out, err := runFor(cmd, 2*time.Minute); err != nil {
		t.Fatalf("the stand-in with the DLL: %v\n%s", err, out)
	}
	run := c.collect(t, dir)
	log, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(blockFile)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ParseAnswer(written[AnswerOffset(len(text)):])
	if err != nil {
		t.Fatal(err)
	}
	if a.Status != StatusOK || a.PolicyInstalled != 1 || a.HooksExpected < PolicyHooks || a.HooksInstalled != a.HooksExpected {
		t.Fatalf("%+v\n%s", a, log)
	}
	return run, string(log)
}

// Catches: the game runs before the policy is on; the stand-in tries its routes at once.
// Oracle: the real DLL in a real process, held to the same judgement.
func TestTheRealDLLPutsThePolicyInForceInAGameBeforeItRuns(t *testing.T) {
	c := newRouteCheck(t)
	if os.Getenv("OW_INJECT_TESTS") != "1" {
		t.Skip("OW_INJECT_TESTS is not 1: this test starts a stand-in game and loads the DLL into it")
	}
	standin, err := os.ReadFile(c.standin)
	if err != nil {
		t.Fatal(err)
	}
	alone := c.alone(t)
	dir := t.TempDir()
	logFile, marker := filepath.Join(dir, "game.log"), filepath.Join(dir, "marker")
	dllLog := func() string {
		data, _ := os.ReadFile(logFile)
		return string(data)
	}
	log := &recordingLog{}
	c.clear()
	sum := sha256.Sum256(standin)
	bnet := Allow{Addr: netip.MustParseAddr("127.0.0.1"), Port: 1119}
	game, err := (&Launcher{Sys: NewSystem(), Log: log}).Launch(Config{
		Game:     c.standin,
		Identity: Identity{Size: int64(len(standin)), SHA256: hex.EncodeToString(sum[:])},
		DLL:      c.dll,
		Bnet:     "127.0.0.1:1119",
		Locale:   LocaleNone,
		Request: Request{
			Log:      logFile,
			Instance: 1,
			Allow:    append(c.allow(), bnet),
		},
		Extra: append([]string{"--marker", marker}, c.args(dir)...),
	})
	if err != nil {
		t.Fatalf("%v\n%s\n%s", err, strings.Join(log.lines, "\n"), dllLog())
	}
	defer game.Process.Close()
	a := game.Answer
	if a.PolicyInstalled != 1 || a.HooksExpected < PolicyHooks || a.HooksInstalled != a.HooksExpected || a.RelayState != RelayNotAsked || a.Commit == "" {
		t.Fatalf("%+v", a)
	}
	code, exited, err := game.Process.Wait(2 * time.Minute)
	if err != nil || !exited || code != 0 {
		t.Fatalf("the game did not end well: exited %v, code %d, %v\n%s", exited, code, err, dllLog())
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal(err)
	}
	text := dllLog()
	judge(t, alone, c.collect(t, dir), text, "")
	for _, want := range []string{"start: commit ", "hooks installed and the self-test passed", "relay: not asked for",
		"start: ended with status 0x00000000"} {
		if !strings.Contains(text, want) {
			t.Errorf("the DLL's log lacks %q:\n%s", want, text)
		}
	}
}
