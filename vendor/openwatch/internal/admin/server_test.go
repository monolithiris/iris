// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package admin

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// lines is a logx.Logger that keeps every line.
type lines []string

func (l *lines) Infof(format string, args ...any) { *l = append(*l, fmt.Sprintf(format, args...)) }
func (l *lines) Warnf(format string, args ...any) { *l = append(*l, "! "+fmt.Sprintf(format, args...)) }

// TestAnAuditedActsLineHoldsItsArguments: the log line of an act that changes something holds the arguments it was
// registered to audit, in their order and quoted, so a recording's log says what was set (a replay sets it again); an
// argument it was not registered to audit (a password) stays out.
func TestAnAuditedActsLineHoldsItsArguments(t *testing.T) {
	var log lines
	s := NewServer(Config{Log: &log})
	s.HandleAudited("switch.set", func(map[string]string) (any, error) { return "set", nil }, "name", "value")
	s.HandleAudited("account.set", func(map[string]string) (any, error) { return "set", nil }, "name")
	s.HandleAudited("season.reset", func(map[string]string) (any, error) { return "set", nil })

	for act, args := range map[string]map[string]string{
		"switch.set":   {"name": "OW174_GOD_MODE", "value": "on"},
		"account.set":  {"name": "A", "password": "secret"},
		"season.reset": {},
	} {
		if reply := s.Do(context.Background(), "admin", act, args); !reply.OK {
			t.Fatalf("%s: %s", act, reply.Error)
		}
	}
	want := map[string]bool{
		`admin: switch.set done name="OW174_GOD_MODE" value="on"`: true,
		`admin: account.set done name="A"`:                        true,
		`admin: season.reset done`:                                true,
	}
	for _, line := range log {
		if !want[line] {
			t.Errorf("unexpected line %q", line)
		}
		delete(want, line)
		if strings.Contains(line, "secret") {
			t.Errorf("an argument that is not audited is logged: %q", line)
		}
	}
	for line := range want {
		t.Errorf("no line %q in %q", line, log)
	}
}

// TestDoNamesTheActorToTheAuditLog: an act the server runs for a chat admin is audited under that admin, one of the surface
// under admin, and one that is not registered runs nothing.
func TestDoNamesTheActorToTheAuditLog(t *testing.T) {
	var actors []string
	s := NewServer(Config{Audit: func(actor, act string, args map[string]string) error {
		actors = append(actors, actor+" "+act+" "+args["name"])
		return nil
	}})
	s.HandleAudited("account.kick", func(map[string]string) (any, error) { return "done", nil }, "name")
	if reply := s.Do(context.Background(), "chat admin Ana", "account.kick", map[string]string{"name": "Bob"}); !reply.OK {
		t.Fatal(reply.Error)
	}
	if reply := s.Do(context.Background(), "chat admin Ana", "account.nothing", nil); reply.OK {
		t.Error("an act that is not registered ran")
	}
	if want := "chat admin Ana account.kick Bob"; len(actors) != 1 || actors[0] != want {
		t.Errorf("audited %q, want %q", actors, want)
	}
}

// TestAnEmptyAuditedArgumentIsLogged: an argument the request holds empty (a switch taken off) is logged as "", one it
// does not hold is left out.
func TestAnEmptyAuditedArgumentIsLogged(t *testing.T) {
	var log lines
	s := NewServer(Config{Log: &log})
	s.HandleAudited("match.set", func(map[string]string) (any, error) { return "set", nil }, "card", "players", "fill")
	if reply := s.Do(context.Background(), "admin", "match.set", map[string]string{"card": "", "players": "1"}); !reply.OK {
		t.Fatal(reply.Error)
	}
	if want := `admin: match.set done card="" players="1"`; len(log) != 1 || log[0] != want {
		t.Fatalf("log %q, want %q", log, want)
	}
}
