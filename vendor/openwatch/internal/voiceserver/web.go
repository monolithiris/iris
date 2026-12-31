// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package voiceserver

// The voice library's web API. The lobby's 51500 hands the client http://<public host>:<HTTP port>/api2 as the API base;
// the library (vivoxsdk 5.18) then asks, by the order of its strings:
//
//	<base>/viv_get_prelogin.php the VCConfiguration: where its XMPP server is
//	<base>/viv_client_events.php telemetry
//	<base>/viv_call_stats.php call statistics
//	<base>/viv_log_client_diags.php diagnostics
//
// The client fetches its prelogin from the configured http:// base and logs in to the XMPP server it names. The
// prelogin answers with the XMPP server, realm, telemetry hosts (pointed at this local server so telemetry stays local),
// RTP timeouts, XMPP ping interval, and user URI limit; no SIP proxy and no STUN entry are included. The voice library
// parses a SIP proxy with a "sip:" prefix and a present block caused local channel joins to fail
// ("ResponseJoinChannel 04 7(5053:...)"). Every other path under the base returns status OK and discards posted bodies.

import (
	"encoding/xml"
	"io"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
)

const (
	webBodyLimit = 64 << 10 // what is read of a request's body
	webInFlight  = 32       // requests answered at once; more get 503
)

// vcServer is one <host><port><tls> block.
type vcServer struct {
	Host string `xml:"host"`
	Port int    `xml:"port"`
	TLS  bool   `xml:"tls"`
}

// vcConfiguration is the prelogin answer; the element names are the library's XPath strings
// (//VCConfiguration/XMPPServer, //host/text(), ...).
type vcConfiguration struct {
	XMLName                 xml.Name `xml:"VCConfiguration"`
	DefaultRealm            string   `xml:"DefaultRealm"`
	XMPPServer              vcServer `xml:"XMPPServer"`
	DefaultWatson           string   `xml:"DefaultWatson"`
	WatsonSampleRate        int      `xml:"WatsonSampleRate"`
	DefaultDyson            string   `xml:"DefaultDyson"`
	DysonSampleRate         int      `xml:"DysonSampleRate"`
	DefaultEureka           string   `xml:"DefaultEureka"`
	EurekaSampleRate        int      `xml:"EurekaSampleRate"`
	NeverRTPTimeout         int      `xml:"NeverRTPTimeout"`
	LostRTPTimeout          int      `xml:"LostRTPTimeout"`
	XmppPingIntervalSeconds int      `xml:"XmppPingIntervalSeconds"`
	MaxUserUriLength        int      `xml:"MaxUserUriLength"`
}

// apiOK is the answer to every other path: the API's response shape with status OK.
type apiOK struct {
	XMLName xml.Name `xml:"response"`
	Status  string   `xml:"level0>status"`
	Code    int      `xml:"level0>body>code"`
	Msg     string   `xml:"level0>body>msg"`
}

type web struct {
	prelogin []byte // the prelogin answer, made once
	ok       []byte
	slots    chan struct{}
	// dialed names the request's host as the XMPP server (Config.Dialed); xmppPort, httpPort and realm make its answer.
	dialed             bool
	xmppPort, httpPort uint16
	realm              string
}

// newWeb answers the API for an XMPP server at host:xmppPort; the telemetry hosts are this server's HTTP port.
// With dialed, a prelogin names the host the request came to (its Host header) when that is Dialable.
func newWeb(host string, xmppPort, httpPort uint16, realm string, dialed bool) *web {
	ok, _ := xml.Marshal(apiOK{Status: "OK", Code: 200, Msg: "ok"})
	return &web{prelogin: prelogin(host, xmppPort, httpPort, realm), ok: append([]byte(xml.Header), ok...),
		dialed: dialed, xmppPort: xmppPort, httpPort: httpPort, realm: realm, slots: make(chan struct{}, webInFlight)}
}

// prelogin is the prelogin answer for an XMPP server at host:xmppPort.
func prelogin(host string, xmppPort, httpPort uint16, realm string) []byte {
	base := "http://" + hostPort(host, httpPort)
	pre, _ := xml.Marshal(vcConfiguration{
		DefaultRealm: realm, XMPPServer: vcServer{Host: host, Port: int(xmppPort)},
		DefaultWatson: base, WatsonSampleRate: 10, DefaultDyson: base, DysonSampleRate: 10, DefaultEureka: base,
		EurekaSampleRate: 10, NeverRTPTimeout: 15, LostRTPTimeout: int(lostRTP.Seconds()), XmppPingIntervalSeconds: 10, MaxUserUriLength: 146,
	})
	return append([]byte(xml.Header), pre...)
}

// hostPort is host:port, an IPv6 address in brackets.
func hostPort(host string, port uint16) string {
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return host + ":" + strconv.Itoa(int(port))
}

// requestHost is the host of a Host header, without its port.
func requestHost(h string) string {
	if host, _, err := net.SplitHostPort(h); err == nil {
		return host
	}
	return h
}

func (w *web) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("X-OpenWatch-License", "LicenseRef-OpenWatch-Snapshot-1.0")
	select {
	case w.slots <- struct{}{}:
		defer func() { <-w.slots }()
	default:
		http.Error(rw, "busy", http.StatusServiceUnavailable)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/api2/") {
		http.NotFound(rw, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodHead {
		http.Error(rw, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	io.Copy(io.Discard, io.LimitReader(r.Body, webBodyLimit))
	name := path.Base(r.URL.Path)
	out := w.ok
	if name == "viv_get_prelogin.php" {
		out = w.prelogin
		if host := requestHost(r.Host); w.dialed && Dialable(host) {
			out = prelogin(host, w.xmppPort, w.httpPort, w.realm)
		}
	}
	rw.Header().Set("Content-Type", "text/xml; charset=utf-8")
	rw.Header().Set("Content-Length", strconv.Itoa(len(out)))
	rw.Header().Set("Cache-Control", "no-cache")
	rw.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		rw.Write(out)
	}
}
