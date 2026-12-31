// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/admin"
	"openwatch/internal/audit"
)

type sent struct {
	act  string
	args map[string]string
}

// atServer puts a server in place of the real one: it answers every act with reply or err, and what it was sent is recorded. The
// repository folder is a temporary one.
func atServer(t *testing.T, reply string, err error) (acts *[]sent, root string) {
	t.Helper()
	acts, root = &[]sent{}, t.TempDir()
	wasCall, wasRoot := callAdmin, findRoot
	t.Cleanup(func() { callAdmin, findRoot = wasCall, wasRoot })
	findRoot = func() (string, error) { return root, nil }
	callAdmin = func(dir, act string, args map[string]string) (json.RawMessage, error) {
		if !strings.HasPrefix(dir, root) {
			t.Errorf("the act went to %s", dir)
		}
		*acts = append(*acts, sent{act, maps.Clone(args)})
		return json.RawMessage(reply), err
	}
	return acts, root
}

type ran struct {
	code        int
	out, errout string
}

func runWith(input string, words ...string) ran {
	var out, errout strings.Builder
	run := runAdmin
	if words[0] == "account" {
		run = runAccount
	}
	code := run(words[1:], strings.NewReader(input), &out, &errout)
	return ran{code, out.String(), errout.String()}
}

// commandTable is the commands of openwatch admin with their acts: the words that have to be there, those that may, and the flags.
var commandTable = []struct{ command, act, words, more, flags string }{
	{"acts", "acts", "", "", ""}, {"info", "server.info", "", "", ""}, {"players", "players", "", "", "fields"}, {"matches", "matches", "", "", ""},
	{"queue-accuracy", "queue.accuracy", "", "", ""}, {"match-end", "match.end", "id", "", ""}, {"suspects", "suspects", "", "", ""}, {"signins-clear", "signins.clear", "", "", ""},
	{"log", "log.tail", "", "limit level", ""}, {"changes", "changes", "", "", ""}, {"settings", "settings", "", "", ""},
	{"setting", "setting.set", "name value", "", ""}, {"switches", "switches", "", "", ""}, {"switch", "switch.set", "name value", "", ""},
	{"audit", "audit.list", "", "limit", ""}, {"audit-head", "audit.head", "", "", ""}, {"audit-verify", "audit.verify", "", "", ""},
	{"events", "events", "", "", "fields"}, {"event", "event.set", "account event", "", "week"}, {"event-all", "event.all", "event", "", "week"},
	{"greet", "event.greet", "account", "", ""}, {"challenges", "challenges", "", "", ""}, {"challenge", "challenge.set", "account challenge", "", ""},
	{"arcade", "arcade", "", "account", "fields"}, {"arcade-set", "arcade.set", "slot group", "", ""}, {"arcade-reset", "arcade.reset", "", "slot", ""},
	{"match", "match", "", "", ""}, {"match-set", "match.set", "card players", "fill", ""}, {"match-default", "match.set", "players", "", ""},
	{"maps", "maps", "", "", "fields"}, {"map-objects", "map.objects", "map", "mode", ""}, {"map-volumes", "map.volumes", "map", "mode", ""},
	{"map-routes", "map.routes", "map", "", ""}, {"card", "card", "", "card", "fields"}, {"card-maps", "card.maps", "card state map", "mode", ""},
	{"card-only", "card.only", "card map", "mode", ""}, {"card-reset", "card.reset", "card", "", ""}, {"snapshot", "match.snapshot", "match", "", ""},
	{"hero", "hero", "account hero", "", ""}, {"ult", "ult", "account", "share", ""}, {"heal", "player.heal", "account", "share bot", ""},
	{"cooldown", "player.cooldown", "account", "button", ""}, {"teleport", "teleport", "account at", "", ""}, {"face", "player.face", "account yaw", "pitch", ""},
	{"bot", "bot", "account hero", "mode place", ""}, {"bot-press", "bot.press", "account buttons ticks", "bot face walk", ""},
	{"bot-ult", "bot.ult", "account", "bot share", ""}, {"bot-hurt", "bot.hurt", "account", "share bot", ""},
	{"bot-teleport", "bot.teleport", "account bot at", "", ""}, {"bodies", "bodies", "", "kind", ""}, {"bots", "bots", "", "account", ""},
	{"bots-off", "bots.remove", "account", "", ""}, {"phase-time", "phase-time", "account seconds", "phase", ""},
	{"mode-var", "mode-var", "account var value", "", ""}, {"mode-state", "mode-state", "account graph node", "", ""},
	{"mode-pass", "mode-pass", "account var", "", ""}, {"start", "start", "account what", "mode players card", ""},
	{"join", "match.join", "account with", "team", ""}, {"team", "team.set", "account side", "", ""}, {"games", "games", "", "", ""},
	{"game-off", "game.remove", "pid started", "", ""}, {"addons", "addons", "", "", ""}, {"addon-on", "addon.on", "name", "", ""},
	{"addon-off", "addon.off", "name", "", ""},
	{"integrity status", "integrity.status", "", "", ""},
	{"integrity sessions", "integrity.sessions", "", "account", "account"},
	{"integrity detections", "integrity.detections", "", "limit", "limit account"},
	{"aimstats", "aimstats.recent", "", "limit", "limit review-only player"},
	{"economy status", "economy.status", "", "", ""},
	{"reward-code create", "reward.code.create", "code", "", "label max-uses per-account-limit expires-at expires-in credits comp-points league-tokens boxes box-type items"},
	{"reward-code list", "reward.code.list", "", "", ""},
	{"reward-code revoke", "reward.code.revoke", "code", "", ""},
	{"accounts", "accounts", "", "", "fields"}, {"account-delete", "account.delete", "name", "", "profile"},
	{"items", "items", "", "", "account hero kind"}, {"give", "account.give", "name items", "", "hero kind"}, {"take", "account.take", "name items", "", "hero kind"},
	{"balance", "account.balance", "name", "", "credits comp-points league-tokens level boxes box-type"}, {"sr-everyone", "sr.all", "queue sr", "", ""},
}

// The commands whose words are read in a way of their own.
var ownForms = []string{"login", "season", "map", "notice", "economy set"}

func TestEveryCommandSendsItsAct(t *testing.T) {
	if n := len(commandTable) + len(ownForms); n != len(adminForms) || n != 84 {
		t.Errorf("the table and the forms have %d and %d commands, want 84", n, len(adminForms))
	}
	for _, c := range commandTable {
		least := strings.Fields(c.words)
		most := append(slices.Clone(least), strings.Fields(c.more)...)
		check := func(names []string, extra []string, flags map[string]string) {
			t.Helper()
			want, words := maps.Clone(flags), []string{}
			for i, name := range names {
				want[name] = fmt.Sprint("w", i)
				words = append(words, want[name])
			}
			act, args, ok := adminForm(c.command, append(words, extra...))
			if !ok || act != c.act || !maps.Equal(args, want) {
				t.Errorf("%s %q %q: %s %v %v, want %s %v", c.command, words, extra, act, args, ok, c.act, want)
			}
		}
		check(least, nil, map[string]string{})
		check(most, nil, map[string]string{})
		flags, given := map[string]string{}, []string{}
		for _, f := range strings.Fields(c.flags) {
			given = append(given, "--"+f, "-5")
			flags[strings.ReplaceAll(f, "-", "_")] = "-5"
		}
		if len(given) > 0 {
			check(most, given, flags)
		}
		for _, count := range []int{len(least) - 1, len(most) + 1} {
			if count < 0 {
				continue
			}
			if _, _, ok := adminForm(c.command, slices.Repeat([]string{"w"}, count)); ok {
				t.Errorf("%s was taken with %d words", c.command, count)
			}
		}
	}
	if _, _, ok := adminForm("mapp", nil); ok {
		t.Error("an unknown command was taken")
	}
}

func TestCommandsReadTheirWords(t *testing.T) {
	for _, c := range []struct {
		words []string
		act   string // "" when they do not fit
		args  map[string]string
	}{
		{[]string{"login"}, "login", nil},
		{[]string{"login", "5"}, "login.set", map[string]string{"limit": "5"}},
		{[]string{"login", "5", "6"}, "", nil},
		{[]string{"season"}, "season", nil},
		{[]string{"season", "3"}, "season.set", map[string]string{"season": "3"}},
		{[]string{"map"}, "map", nil},
		{[]string{"map", "King's", "Row"}, "map.set", map[string]string{"map": "King's Row"}},
		{[]string{"notice"}, "", nil},
		{[]string{"notice", "back", "--", "soon"}, "notice.all", map[string]string{"text": "back -- soon"}},
		{[]string{"log", "warn"}, "log.tail", map[string]string{"level": "warn"}},
		{[]string{"log", "20", "warn"}, "log.tail", map[string]string{"limit": "20", "level": "warn"}},
		{[]string{"setting", "OW174_X", ""}, "setting.set", map[string]string{"name": "OW174_X", "value": ""}},
		{[]string{"switch", "OW174_X", "--on"}, "switch.set", map[string]string{"name": "OW174_X", "value": "--on"}},
		{[]string{"start", "A", "Hanamura", "auto", "", "0x1"}, "start",
			map[string]string{"account": "A", "what": "Hanamura", "mode": "auto", "players": "", "card": "0x1"}},
		{[]string{"face", "A", "at", "1,2,3"}, "player.face", map[string]string{"account": "A", "yaw": "at", "pitch": "1,2,3"}},
		{[]string{"give", "--hero", "Ana", "A", "--kind=skin", "all"}, "account.give",
			map[string]string{"name": "A", "items": "all", "hero": "Ana", "kind": "skin"}},
		{[]string{"balance", "A", "--comp-points", "+5", "--comp-points=-6"}, "account.balance", map[string]string{"name": "A", "comp_points": "-6"}},
		{[]string{"balance", "A", "--gold", "5"}, "", nil},
		{[]string{"balance", "A", "--credits"}, "", nil},
		{[]string{"card", "--fields", "all", "Quick Play"}, "card", map[string]string{"card": "Quick Play", "fields": "all"}},
		{[]string{"integrity", "status"}, "integrity.status", nil},
		{[]string{"economy", "set"}, "", nil},
		{[]string{"economy", "set", "progression"}, "economy.set", map[string]string{"mode": "progression"}},
		{[]string{"economy", "set", "--xp-multiplier", "2.0"}, "economy.set", map[string]string{"xp_multiplier": "2.0"}},
		{[]string{"reward-code", "list"}, "reward.code.list", nil},
	} {
		act, args, ok := adminForm(c.words[0], c.words[1:])
		if ok != (c.act != "") || act != c.act || len(args) != len(c.args) || !maps.Equal(args, c.args) {
			t.Errorf("%q: %s %v %v, want %q %v", c.words, act, args, ok, c.act, c.args)
		}
	}
}

func TestWordsThatDoNotFitSendNothing(t *testing.T) {
	acts, _ := atServer(t, `"done"`, nil)
	for _, words := range [][]string{{"admin"}, {"admin", "help"}, {"admin", "-h"}, {"admin", "--help"}, {"admin", "nonsense"}, {"admin", "match-end"},
		{"admin", "repair-audit", "now"}, {"admin", "account-create"}, {"admin", "account-create", "A", "B"}, {"admin", "account-password", "A", "B", "--password-stdin"},
		{"account"}, {"account", "--help"}, {"account", "nonsense", "A"}, {"account", "ban"}, {"account", "ban-address", "A"}, {"account", "kick", "A", "B"}, {"account", "suspend", "A"}, {"account", "sr-tank", "A"}} {
		if got := runWith("pw\n", words...); got.code != 2 || got.out != "" || !strings.HasPrefix(got.errout, "usage: openwatch "+words[0]) {
			t.Errorf("%q: exit %d, stdout %q, stderr %.60q", words, got.code, got.out, got.errout)
		}
	}
	for _, words := range [][]string{{"admin", "account-create", "a/b", "--password-stdin"}, {"account", "kick", "a/b"}, {"account", "admin", "A", "maybe"}, {"account", "list", "x"}} {
		if got := runWith("pw\n", words...); got.code != 2 || got.out != "" || !strings.HasPrefix(got.errout, "openwatch "+words[0]+": ") {
			t.Errorf("%q: exit %d, stdout %q, stderr %.60q", words, got.code, got.out, got.errout)
		}
	}
	if len(*acts) != 0 {
		t.Errorf("the server was sent %v", *acts)
	}
}

func TestAnActThatFailsEndsWithOne(t *testing.T) {
	atServer(t, "", admin.ErrNoServer)
	if got := runWith("", "admin", "info"); got.code != 1 || got.out != "" || !strings.Contains(got.errout, "no server runs on this PC") || !strings.Contains(got.errout, "openwatch serve") {
		t.Errorf("without a server: %+v", got)
	}
	atServer(t, "", errors.New("the whole text; of the act (all of it)"))
	if got := runWith("", "account", "kick", "Ana"); got.code != 1 || got.out != "" || got.errout != "openwatch account: the whole text; of the act (all of it)\n" {
		t.Errorf("an act that fails: %+v", got)
	}
	findRoot = func() (string, error) { return "", errors.New("no repository here") }
	if got := runWith("", "admin", "nonsense"); got.code != 1 || !strings.Contains(got.errout, "no repository here") {
		t.Errorf("without a repository folder: %+v", got)
	}
}

func TestAccountCommandsSendTheirAct(t *testing.T) {
	acts, _ := atServer(t, `"done"`, nil)
	for _, c := range []struct {
		words string
		act   string
		args  map[string]string
	}{
		{"list", "accounts", nil},
		{"delete Ana", "account.delete", map[string]string{"name": "Ana"}},
		{"ban Ana", "account.ban", map[string]string{"name": "Ana", "reason": ""}},
		{"ban Ana aim bot", "account.ban", map[string]string{"name": "Ana", "reason": "aim bot"}},
		{"ban-ip Ana aim help", "account.ban-ip", map[string]string{"name": "Ana", "reason": "aim help"}},
		{"ban-address Ana 203.0.113.7", "account.ban-address", map[string]string{"name": "Ana", "address": "203.0.113.7"}},
		{"suspend Ana 7d bad words", "account.suspend", map[string]string{"name": "Ana", "until": "7d", "reason": "bad words"}},
		{"silence Ana permanent", "account.silence", map[string]string{"name": "Ana", "until": "permanent", "reason": ""}},
		{"comp-suspend Ana season", "account.comp-suspend", map[string]string{"name": "Ana", "until": "season"}},
		{"sr-open Ana 2500", "account.sr", map[string]string{"name": "Ana", "queue": "open", "sr": "2500"}},
		{"sr-all Ana 2500", "account.sr", map[string]string{"name": "Ana", "queue": "all", "sr": "2500"}},
		{"letter Ana thanks", "account.letter", map[string]string{"name": "Ana", "type": "thanks"}},
		{"say Ana hello there", "account.say", map[string]string{"name": "Ana", "text": "hello there"}},
		{"unavoid Ana", "account.unavoid", map[string]string{"name": "Ana", "player": ""}},
		{"admin Ana on", "account.admin", map[string]string{"name": "Ana", "on": "true"}},
		{"admin Ana off", "account.admin", map[string]string{"name": "Ana", "on": "false"}},
		{"comp-unsuspend Ana", "account.comp-unsuspend", map[string]string{"name": "Ana"}},
	} {
		*acts = nil
		got := runWith("", append([]string{"account"}, strings.Fields(c.words)...)...)
		if got.code != 0 || got.out != "done\n" || len(*acts) != 1 || (*acts)[0].act != c.act || !maps.Equal((*acts)[0].args, c.args) {
			t.Errorf("%s: %+v sent %v, want %s %v", c.words, got, *acts, c.act, c.args)
		}
	}
	if len(accountWords)+1 != 26 {
		t.Errorf("openwatch account has %d commands, want 26", len(accountWords)+1)
	}
}

// Catches: a password on the way to the server, in the output, or in an error, where only its verifier may go.
func TestAccountCreateSendsOnlyAVerifier(t *testing.T) {
	acts, _ := atServer(t, "", errors.New("refused"))
	const secret = "a distinctive secret"
	got := runWith(secret+"\n", "account", "create", "--password-stdin", "Ana")
	if got.code != 1 || len(*acts) != 1 || (*acts)[0].act != "account.set" {
		t.Fatalf("%+v sent %v", got, *acts)
	}
	args := (*acts)[0].args
	if len(args) != 5 || args["name"] != "Ana" || args["new"] != "1" || args["iterations"] == "" || len(args["salt"]) < 16 || len(args["verifier"]) < 256 {
		t.Errorf("the arguments are %v", args)
	}
	if all := fmt.Sprint(args, got); strings.Contains(all, secret) || strings.Contains(all, fmt.Sprintf("%x", secret)) {
		t.Error("the password is shown or sent")
	}
	*acts = nil
	runWith(secret+"\n", "account", "password", "Ana", "--password-stdin")
	if len(*acts) != 1 || (*acts)[0].args["new"] != "0" {
		t.Errorf("a new password sent %v", *acts)
	}
}

func TestAdminAccountCreateSendsThePasswordToTheServerAlone(t *testing.T) {
	acts, _ := atServer(t, `{"account":"Ana","message":"the account Ana is made","note":"sign in"}`, nil)
	got := runWith("secret\n", "admin", "account-create", "Ana", "--password-stdin")
	if got.code != 0 || got.out != "the account Ana is made\nsign in\n" || strings.Contains(got.out+got.errout, "secret") {
		t.Errorf("%+v", got)
	}
	runWith("secret\n", "admin", "account-password", "Ana", "--password-stdin")
	if len(*acts) != 2 || (*acts)[0].act != "account.create" || (*acts)[1].act != "account.password" || !maps.Equal((*acts)[0].args, map[string]string{"name": "Ana", "password": "secret"}) {
		t.Errorf("sent %v", *acts)
	}
	*acts = nil
	if got := runWith("\n", "admin", "account-create", "Ana", "--password-stdin"); got.code != 1 || len(*acts) != 0 {
		t.Errorf("an empty password: %+v sent %v", got, *acts)
	}
}

// readTyped is a readPassword that gives the texts one after another, as if they were typed.
func readTyped(texts *[]string) func(string, bool, io.Reader, io.Writer) ([]byte, error) {
	return func(string, bool, io.Reader, io.Writer) ([]byte, error) {
		text := (*texts)[0]
		*texts = (*texts)[1:]
		return []byte(text), nil
	}
}

func TestTwoTypedPasswordsMustAgree(t *testing.T) {
	acts, _ := atServer(t, `"done"`, nil)
	was := readPassword
	t.Cleanup(func() { readPassword = was })
	typed := []string{"first", "second", "same", "same"}
	readPassword = readTyped(&typed)
	if got := runWith("", "admin", "account-create", "Ana"); got.code != 1 || len(*acts) != 0 || strings.Contains(got.errout, "first") {
		t.Errorf("two that differ: %+v sent %v", got, *acts)
	}
	if got := runWith("", "admin", "account-create", "Ana"); got.code != 0 || len(*acts) != 1 {
		t.Errorf("two that agree: %+v sent %v", got, *acts)
	}
}

func TestRepairAuditCutsTheHalfWrittenLine(t *testing.T) {
	acts, root := atServer(t, "", nil)
	p, err := adminPaths()
	if err != nil || !strings.HasPrefix(p.AuditLog, root) {
		t.Fatalf("the audit log is %s, %v", p.AuditLog, err)
	}
	if err := os.MkdirAll(filepath.Dir(p.AuditLog), 0o755); err != nil {
		t.Fatal(err)
	}
	log, err := audit.Open(p.AuditLog)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := log.Append("admin", "account.ban", map[string]string{"name": "Ana"}); err != nil {
		t.Fatal(err)
	}
	if got := runWith("", "admin", "repair-audit"); got.code != 1 || got.errout == "" {
		t.Errorf("while a server holds the log: %+v", got)
	}
	log.Close()
	if got := runWith("", "admin", "repair-audit"); got.code != 1 {
		t.Errorf("a log without a damage: %+v", got)
	}
	f, err := os.OpenFile(p.AuditLog, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(f, `{"seq":2,"ti`)
	f.Close()
	if got := runWith("", "admin", "repair-audit"); got.code != 0 || !strings.Contains(got.out, "2") {
		t.Errorf("a half-written line: %+v", got)
	}
	if entries, err := audit.Recent(p.AuditLog, 0, 10); err != nil || len(entries) != 2 {
		t.Errorf("the mended log has %v, %v", entries, err)
	}
	if len(*acts) != 0 {
		t.Errorf("the server was sent %v", *acts)
	}
}

func TestTheUsageNamesEveryCommand(t *testing.T) {
	has := func(usage, command string) bool {
		return slices.ContainsFunc(strings.Split(usage, "\n"), func(line string) bool {
			return line == "  "+command || strings.HasPrefix(line, "  "+command+" ")
		})
	}
	for command := range adminForms {
		if !has(adminUsage, command) {
			t.Errorf("the usage of openwatch admin has no %s", command)
		}
	}
	for _, command := range []string{"repair-audit", "account-create", "account-password"} {
		if !has(adminUsage, command) {
			t.Errorf("the usage of openwatch admin has no %s", command)
		}
	}
	for command := range accountWords {
		if !has(accountUsage, command) {
			t.Errorf("the usage of openwatch account has no %s", command)
		}
	}
}
