// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"errors"
	"net"
	"testing"
	"time"

	"openwatch/internal/srp"
)

type refusingRecords struct{}

func (refusingRecords) FirstReply(string) (srp.Verifier, error) {
	return srp.Verifier{}, errors.New("no")
}

// FuzzServeConn gives the server's connection handler any bytes a peer may send first: it must return (never hang past the
// deadline, never panic) and must not keep the connection tracked.
func FuzzServeConn(f *testing.F) {
	f.Add([]byte("OWS3\x01"))
	f.Add(append([]byte("OWS3\x01\x03abc"), make([]byte, groupLen)...))
	f.Add(append([]byte("OWS3\x02"), make([]byte, 40)...))
	f.Add(append([]byte("OWS3\x03\x03abc\x08"), make([]byte, 8+4+groupLen+proofLen)...))
	f.Add([]byte("OWS3\x01\xff"))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		s, err := NewServer(Config{
			Records: refusingRecords{}, Welcome: func(string, string) Welcome { return Welcome{} },
			Channel: func(string, *Channel) {}, ExchangeTimeout: 200 * time.Millisecond, ChannelTimeout: 200 * time.Millisecond,
		})
		if err != nil {
			t.Fatal(err)
		}
		server, client := net.Pipe()
		if !s.track(server) {
			t.Fatal("not tracked")
		}
		s.wg.Add(1)
		done := make(chan struct{})
		go func() { s.serveConn(server); close(done) }()
		go func() { _, _ = client.Write(data); client.Close() }()
		go func() {
			buf := make([]byte, 512)
			for {
				if _, err := client.Read(buf); err != nil {
					return
				}
			}
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("the handler did not return")
		}
		s.mu.Lock()
		n := len(s.conns)
		s.mu.Unlock()
		if n != 0 {
			t.Fatalf("%d connections still tracked", n)
		}
	})
}
