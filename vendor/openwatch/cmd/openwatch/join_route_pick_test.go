// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"context"
	"errors"
	"testing"

	"openwatch/internal/signon"
)

// The loopback request is sent once more after a try that got no answer, and never after a refusal or an answer: the server
// names loopback before it answers, so a lost answer must be asked again, and a refusal moved nothing.
// Catches: a single try, which leaves the launcher direct while the server names loopback; a retry of a refusal.
func TestTheLoopbackRequestIsAskedAgainOnlyAfterNoAnswer(t *testing.T) {
	for _, c := range []struct {
		name  string
		first error
		tries int
		want  error
	}{
		{"no answer, then go on", context.DeadlineExceeded, 2, nil},
		{"refused", signon.ErrNoLoopbackGame, 1, signon.ErrNoLoopbackGame},
		{"go on", nil, 1, nil},
	} {
		tries := 0
		err := loopbackGame(context.Background(), func(ctx context.Context) error {
			if _, ok := ctx.Deadline(); !ok {
				t.Fatalf("%s: a try with no time of its own", c.name)
			}
			if tries++; tries == 1 {
				return c.first
			}
			return nil
		})
		if tries != c.tries || !errors.Is(err, c.want) {
			t.Errorf("%s: %d tries, %v; want %d, %v", c.name, tries, err, c.tries, c.want)
		}
	}
	tries := 0
	err := loopbackGame(context.Background(), func(context.Context) error { tries++; return context.DeadlineExceeded })
	if tries != 2 || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("never an answer: %d tries, %v; want 2 and the last try's error", tries, err)
	}
}
