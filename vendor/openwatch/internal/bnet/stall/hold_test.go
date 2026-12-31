// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stall

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestHoldReportsTheLocalConnectionLifetime(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	events := make(chan bool, 2)
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, l, Config{OnHold: func(open bool) { events <- open }}) }()
	conn, err := net.DialTimeout("tcp4", l.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, want := range []bool{true, false} {
		if !want {
			conn.Close()
		}
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("connection open %t, want %t", got, want)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
