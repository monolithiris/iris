// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package logx

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A server's log, in its window and in its file, holds no player's address; one address keeps one tag.
func TestAServersLogHidesPlayersAddresses(t *testing.T) {
	dir := t.TempDir()
	window, err := os.Create(filepath.Join(dir, "window"))
	if err != nil {
		t.Fatal(err)
	}
	defer window.Close()
	path := filepath.Join(dir, "x.log")
	l, err := OpenBudget(window, path, 2)
	if err != nil {
		t.Fatal(err)
	}
	l.Infof(`[signon] %s signed in as "one"`, "203.0.113.7")
	l.Warnf(`[game %s two] still here`, "203.0.113.7:50123")
	l.Infof(`[voice] "three" logged in from %s.`, "198.51.100.20")
	l.Infof("[lobby] read tcp4 10.77.0.2:13724->[::ffff:203.0.113.7]:9: i/o timeout, 127.0.0.1:5, 192.168.1.2, build 1.74.0.0.104319, 12.5 ms")
	l.Close()
	for _, name := range []string{window.Name(), path} {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		for _, address := range []string{"203.0.113", "198.51.100"} {
			if strings.Contains(text, address) {
				t.Errorf("%s holds the address %s:\n%s", filepath.Base(name), address, text)
			}
		}
		tags := regexp.MustCompile(`ip-[0-9a-f]{8}`).FindAllString(text, -1)
		if len(tags) != 4 || tags[0] != tags[1] || tags[0] != tags[3] || tags[0] == tags[2] {
			t.Errorf("%s has the tags %v, want one for each address", filepath.Base(name), tags)
		}
		for _, kept := range []string{`signed in as "one"`, tags[0] + ":50123 two]", "10.77.0.2:13724", "127.0.0.1:5", "192.168.1.2", "1.74.0.0.104319", "12.5 ms"} {
			if !strings.Contains(text, kept) {
				t.Errorf("%s lost %q:\n%s", filepath.Base(name), kept, text)
			}
		}
	}
}

// The log of a joining player's own PC keeps the server's address, which that player typed.
func TestAJoinersLogKeepsTheServersAddress(t *testing.T) {
	path := filepath.Join(t.TempDir(), "join.log")
	l, err := Open(&strings.Builder{}, path)
	if err != nil {
		t.Fatal(err)
	}
	l.Infof("joining 203.0.113.7:13724")
	l.Close()
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "joining 203.0.113.7:13724") {
		t.Fatalf("the log file holds %q", b)
	}
}
