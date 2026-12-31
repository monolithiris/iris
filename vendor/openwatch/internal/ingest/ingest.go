// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package ingest receives HTTP telemetry posts from clients and stores them in the telemetry log.
//
// Clients post to an ingest path ending in /data, sending either a single application/octet-stream event or a
// multipart/mixed batch with boundary telem-boundary (each part application/octet-stream). Each event is a
// Blizzard.Telemetry.Envelope protobuf with context (field 1), package and message names joined by "/" (fields 2 and 3),
// payload (field 4), and flow metadata (field 10). Clients treat 2xx as delivered, retry 5xx/network failures, and drop
// other responses.
package ingest

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openwatch/internal/telemetry"
)

// maxBody bounds accepted request sizes well above typical client batch limits (up to 5 events / 50 KB).
const (
	maxBody             = 1 << 20
	maxSeenPaths        = 1024
	maxParts            = 32
	maxInFlight         = 64
	maxRemoteRateKeys   = 2048
	remoteRateBurst     = 30.0
	remoteRatePerSecond = 5.0
)

type rateBucket struct {
	tokens float64
	at     time.Time
}

// Event is the value of one kept event.
type Event struct {
	From    string `json:"from,omitempty"`    // the sender's address, when its account is not known
	Context []byte `json:"context,omitempty"` // field 1
	Payload []byte `json:"payload,omitempty"` // field 4: the event's own message
	Flow    []byte `json:"flow,omitempty"`    // field 10
	Raw     []byte `json:"raw,omitempty"`     // a body or a part that is not an envelope
	// ContextFields, PayloadFields, and FlowFields are Context, Payload, and Flow decoded by schema (or field number).
	ContextFields map[string]any `json:"context_fields,omitempty"`
	PayloadFields map[string]any `json:"payload_fields,omitempty"`
	FlowFields    map[string]any `json:"flow_fields,omitempty"`
}

// Handler serves the client's telemetry routes. By default (Log == nil or
// Discard == true), telemetry posts are drained and acknowledged with HTTP 200
// OK without decoding or persisting SystemSpecifications, HostInfo, or sender
// IP addresses to disk. Events are written only when an operator explicitly
// provides a Log and leaves Discard false. Account identifies the sender from
// the connection stored by ConnContext because telemetry requests carry no
// credentials.
type Handler struct {
	Log      *telemetry.Log
	Discard  bool
	Account  func(net.Conn) (string, error)
	Logf     func(format string, args ...any) // logs the first request of each method and path; nil: none
	seenMu   sync.Mutex
	seen     map[string]struct{}
	rateMu   sync.Mutex
	rates    map[string]*rateBucket
	inFlight atomic.Int32
}

func (h *Handler) allowRemote(remoteAddr string) bool {
	ap, err := netip.ParseAddrPort(remoteAddr)
	if err != nil {
		return true
	}
	addr := ap.Addr().Unmap()
	if addr.IsLoopback() {
		return true
	}
	key := addr.String()
	if addr.Is6() {
		key = netip.PrefixFrom(addr, 48).Masked().String()
	}
	now := time.Now()
	h.rateMu.Lock()
	defer h.rateMu.Unlock()
	if h.rates == nil {
		h.rates = make(map[string]*rateBucket)
	}
	b, ok := h.rates[key]
	if !ok {
		if len(h.rates) >= maxRemoteRateKeys {
			var oldestKey string
			var oldest time.Time
			for k, v := range h.rates {
				if oldestKey == "" || v.at.Before(oldest) {
					oldestKey, oldest = k, v.at
				}
			}
			if oldestKey != "" {
				delete(h.rates, oldestKey)
			}
		}
		b = &rateBucket{tokens: remoteRateBurst, at: now}
		h.rates[key] = b
	} else if dt := now.Sub(b.at).Seconds(); dt > 0 {
		b.tokens = min(b.tokens+dt*remoteRatePerSecond, remoteRateBurst)
		b.at = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (h *Handler) recordFirst(method, path string) bool {
	key := method + " " + path
	h.seenMu.Lock()
	defer h.seenMu.Unlock()
	if h.seen == nil {
		h.seen = make(map[string]struct{})
	}
	if _, ok := h.seen[key]; ok {
		return false
	}
	if len(h.seen) >= maxSeenPaths {
		return false
	}
	h.seen[key] = struct{}{}
	return true
}

type connKey struct{}

// ConnContext is the http.Server's ConnContext a Handler needs.
func ConnContext(ctx context.Context, conn net.Conn) context.Context {
	return context.WithValue(ctx, connKey{}, conn)
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-OpenWatch-License", "LicenseRef-OpenWatch-Snapshot-1.0")
	if h.inFlight.Add(1) > maxInFlight {
		h.inFlight.Add(-1)
		http.Error(w, "", http.StatusServiceUnavailable)
		return
	}
	defer h.inFlight.Add(-1)
	if !h.allowRemote(r.RemoteAddr) {
		http.Error(w, "", http.StatusTooManyRequests)
		return
	}
	if h.Logf != nil && h.recordFirst(r.Method, r.URL.Path) {
		h.Logf("[ingest] first %s %q", r.Method, r.URL.Path)
	}
	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/data"):
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if err != nil {
			http.Error(w, "", http.StatusRequestEntityTooLarge)
			return
		}
		if h.Discard || h.Log == nil {
			// Privacy-safe default: accept and acknowledge client telemetry without writing
			// SystemSpecifications, HostInfo, or sender IPs to disk.
			w.WriteHeader(http.StatusOK)
			return
		}
		account := ""
		if conn, ok := r.Context().Value(connKey{}).(net.Conn); ok && h.Account != nil {
			account, _ = h.Account(conn)
		}
		for _, raw := range parts(r.Header.Get("Content-Type"), body) {
			group, e := envelope(raw)
			if account == "" {
				e.From = r.RemoteAddr
			}
			h.Log.Add(telemetry.Report{Source: "ingest", Account: account, Group: group, Value: e})
		}
		w.WriteHeader(http.StatusOK)
	case strings.HasSuffix(r.URL.Path, "/health"):
		// Return 200 OK if queried.
		w.WriteHeader(http.StatusOK)
	case strings.Contains(r.URL.Path, "/flowrules/"):
		// Return an empty CSV rule set so the client releases queued telemetry events.
		w.WriteHeader(http.StatusOK)
	default:
		http.NotFound(w, r)
	}
}

// parts are the events of a body: each part of a multipart one, else the body. A multipart body that does not read
// whole is kept as one.
func parts(contentType string, body []byte) [][]byte {
	media, params, err := mime.ParseMediaType(contentType)
	if err != nil || media != "multipart/mixed" || params["boundary"] == "" {
		return [][]byte{body}
	}
	var out [][]byte
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	for len(out) < maxParts {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			return [][]byte{body}
		}
		raw, err := io.ReadAll(io.LimitReader(part, maxBody))
		if err != nil {
			return [][]byte{body}
		}
		out = append(out, raw)
	}
	return out
}

// envelope reads an event: its name and its fields, or the bytes as they came when they are not an envelope.
func envelope(raw []byte) (string, Event) {
	var e Event
	var names [2]string
	for p := raw; len(p) > 0; {
		tag, n := binary.Uvarint(p)
		if n <= 0 || tag&7 != 2 {
			return "", Event{Raw: raw}
		}
		p = p[n:]
		size, n := binary.Uvarint(p)
		if n <= 0 || size > uint64(len(p)-n) {
			return "", Event{Raw: raw}
		}
		value := p[n : n+int(size)]
		p = p[n+int(size):]
		switch tag >> 3 {
		case 1:
			e.Context = value
		case 2:
			names[0] = string(value)
		case 3:
			names[1] = string(value)
		case 4:
			e.Payload = value
		case 10:
			e.Flow = value
		default:
			return "", Event{Raw: raw}
		}
	}
	fullName := names[0] + "/" + names[1]
	e.ContextFields = messageNamed("Blizzard.Telemetry.Context", e.Context, 0)
	e.PayloadFields = messageNamed(fullName, e.Payload, 0)
	e.FlowFields = messageNamed("Blizzard.Telemetry.Envelope.FlowInfo", e.Flow, 0)
	return fullName, e
}
