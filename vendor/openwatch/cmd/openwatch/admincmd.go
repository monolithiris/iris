// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
	"openwatch/internal/audit"
	"openwatch/internal/paths"
)

// callAdmin sends an act to the server on this PC; the tests put their own function here.
var callAdmin = admin.Call

// adminPaths are the paths of the repository folder the program runs in.
func adminPaths() (paths.Paths, error) {
	root, err := findRoot()
	if err != nil {
		return paths.Paths{}, err
	}
	return paths.New(root), nil
}

// adminRun is one run of openwatch admin or openwatch account (command). Its methods give the exit code.
type adminRun struct {
	command        string
	stdout, stderr io.Writer
	paths          paths.Paths
}

// fail writes an error on one line of the standard error output.
func (r adminRun) fail(code int, err error) int {
	fmt.Fprintf(r.stderr, "openwatch %s: %v\n", r.command, err)
	return code
}

// send sends an act and prints its result.
func (r adminRun) send(act string, args map[string]string) int {
	result, err := callAdmin(r.paths.AdminDir, act, args)
	switch {
	case errors.Is(err, admin.ErrNoServer):
		return r.fail(1, errors.New("no server runs on this PC: openwatch serve or openwatch play starts one"))
	case err != nil:
		return r.fail(1, err)
	}
	if args["fields"] == "" { // who asks for fields wants what no short form shows
		if text, ok := formatReply(act, result); ok {
			fmt.Fprintln(r.stdout, text)
			return 0
		}
	}
	var out bytes.Buffer
	if json.Indent(&out, result, "", "  ") != nil {
		out.Reset()
		out.Write(result)
	}
	fmt.Fprintln(r.stdout, out.String())
	return 0
}

func isHelp(args []string) bool {
	return len(args) == 0 || slices.Contains([]string{"help", "-h", "--help"}, args[0])
}

// runAdmin is the command openwatch admin.
func runAdmin(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	usage := func() int {
		fmt.Fprint(stderr, adminUsage)
		return 2
	}
	if isHelp(args) {
		return usage()
	}
	run := adminRun{command: "admin", stdout: stdout, stderr: stderr}
	var err error
	if run.paths, err = adminPaths(); err != nil {
		return run.fail(1, err)
	}
	switch command, words := args[0], args[1:]; command {
	case "repair-audit":
		if len(words) > 0 {
			return usage()
		}
		return run.repairAudit()
	case "account-create", "account-password":
		names, fromStdin := takePasswordFlag(words)
		if len(names) != 1 {
			return usage()
		}
		return run.sendPassword(strings.Replace(command, "-", ".", 1), names[0], fromStdin, stdin)
	default:
		act, actArgs, ok := adminForm(command, words)
		if !ok {
			return usage()
		}
		return run.send(act, actArgs)
	}
}

// repairAudit mends the audit log of a server that is stopped.
func (r adminRun) repairAudit() int {
	entry, err := audit.Repair(r.paths.AuditLog, "admin")
	if err != nil {
		return r.fail(1, err)
	}
	fmt.Fprintf(r.stdout, "the audit log is mended: entry %d records the repair\n", entry.Seq)
	return 0
}

// sendPassword gives the server a new password as it is, over the loopback surface: account.create and account.password make the
// verifier themselves.
func (r adminRun) sendPassword(act, name string, fromStdin bool, stdin io.Reader) int {
	if err := accounts.ValidName(name); err != nil {
		return r.fail(2, err)
	}
	password, err := readNewPassword(name, fromStdin, stdin, r.stdout)
	if err != nil {
		return r.fail(1, err)
	}
	text := string(password)
	clear(password)
	return r.send(act, map[string]string{"name": name, "password": text})
}

// form is how a command's words are read.
type form struct {
	act   string
	names []string // the arguments that the words are, by position
	least int      // how many words there must be
	flags []string // the --NAME VALUE options it takes
	// set is the act when there are words, for a command that shows something without one and else sets it.
	set string
	// joined: all words together are the first argument.
	joined bool
}

// formOf reads a line of adminForms: the act, and after a | the one it is with words; then the words, those in [] may be left out and
// one that ends in ... takes all the rest; then the options.
func formOf(line string) form {
	parts := strings.Fields(line)
	var f form
	f.act, f.set, _ = strings.Cut(parts[0], "|")
	for _, part := range parts[1:] {
		if flag, ok := strings.CutPrefix(part, "--"); ok {
			f.flags = append(f.flags, flag)
			continue
		}
		if !strings.HasPrefix(part, "[") {
			f.least++
		}
		part = strings.Trim(part, "[]")
		f.joined = f.joined || strings.HasSuffix(part, "...")
		f.names = append(f.names, strings.TrimSuffix(part, "..."))
	}
	return f
}

// adminForms are the commands that send one act (formOf).
var adminForms = map[string]form{
	"acts":          formOf("acts"),
	"info":          formOf("server.info"),
	"changes":       formOf("changes"),
	"log":           formOf("log.tail [limit] [level]"),
	"settings":      formOf("settings"),
	"setting":       formOf("setting.set name value"),
	"switches":      formOf("switches"),
	"switch":        formOf("switch.set name value"),
	"audit":         formOf("audit.list [limit]"),
	"audit-head":    formOf("audit.head"),
	"audit-verify":  formOf("audit.verify"),
	"signins-clear": formOf("signins.clear"),
	"login":         formOf("login|login.set [limit]"),
	"notice":        formOf("notice.all text..."),

	"players":        formOf("players --fields"),
	"matches":        formOf("matches"),
	"match-end":      formOf("match.end id"),
	"queue-accuracy": formOf("queue.accuracy"),
	"snapshot":       formOf("match.snapshot match"),
	"suspects":       formOf("suspects"),

	"events":     formOf("events --fields"),
	"event":      formOf("event.set account event --week"),
	"event-all":  formOf("event.all event --week"),
	"greet":      formOf("event.greet account"),
	"challenges": formOf("challenges"),
	"challenge":  formOf("challenge.set account challenge"),

	"arcade":       formOf("arcade [account] --fields"),
	"arcade-set":   formOf("arcade.set slot group"),
	"arcade-reset": formOf("arcade.reset [slot]"),
	"season":       formOf("season|season.set [season]"),

	"map":           formOf("map|map.set [map...]"),
	"match":         formOf("match"),
	"match-set":     formOf("match.set card players [fill]"),
	"match-default": formOf("match.set players"),
	"card":          formOf("card [card] --fields"),
	"card-maps":     formOf("card.maps card state map [mode]"),
	"card-only":     formOf("card.only card map [mode]"),
	"card-reset":    formOf("card.reset card"),

	"maps":        formOf("maps --fields"),
	"map-objects": formOf("map.objects map [mode]"),
	"map-volumes": formOf("map.volumes map [mode]"),
	"map-routes":  formOf("map.routes map"),

	"start":        formOf("start account what [mode] [players] [card]"),
	"join":         formOf("match.join account with [team]"),
	"team":         formOf("team.set account side"),
	"hero":         formOf("hero account hero"),
	"ult":          formOf("ult account [share]"),
	"heal":         formOf("player.heal account [share] [bot]"),
	"cooldown":     formOf("player.cooldown account [button]"),
	"teleport":     formOf("teleport account at"),
	"face":         formOf("player.face account yaw [pitch]"),
	"bot":          formOf("bot account hero [mode] [place]"),
	"bot-press":    formOf("bot.press account buttons ticks [bot] [face] [walk]"),
	"bot-ult":      formOf("bot.ult account [bot] [share]"),
	"bot-hurt":     formOf("bot.hurt account [share] [bot]"),
	"bot-teleport": formOf("bot.teleport account bot at"),
	"bodies":       formOf("bodies [kind]"),
	"bots":         formOf("bots [account]"),
	"bots-off":     formOf("bots.remove account"),
	"phase-time":   formOf("phase-time account seconds [phase]"),
	"mode-var":     formOf("mode-var account var value"),
	"mode-state":   formOf("mode-state account graph node"),
	"mode-pass":    formOf("mode-pass account var"),

	"games":    formOf("games"),
	"game-off": formOf("game.remove pid started"),

	"addons":               formOf("addons"),
	"addon-on":             formOf("addon.on name"),
	"addon-off":            formOf("addon.off name"),
	"integrity status":     formOf("integrity.status"),
	"integrity sessions":   formOf("integrity.sessions [account] --account"),
	"integrity detections": formOf("integrity.detections [limit] --limit --account"),
	"aimstats":             formOf("aimstats.recent [limit] --limit --review-only --player"),
	"economy status":       formOf("economy.status"),
	"economy set":          formOf("economy.set [mode] --mode --xp-multiplier"),
	"reward-code create":   formOf("reward.code.create code --label --max-uses --per-account-limit --expires-at --expires-in --credits --comp-points --league-tokens --boxes --box-type --items"),
	"reward-code list":     formOf("reward.code.list"),
	"reward-code revoke":   formOf("reward.code.revoke code"),

	"accounts":       formOf("accounts --fields"),
	"account-delete": formOf("account.delete name --profile"),
	"items":          formOf("items --account --hero --kind"),
	"give":           formOf("account.give name items --hero --kind"),
	"take":           formOf("account.take name items --hero --kind"),
	"balance":        formOf("account.balance name --credits --comp-points --league-tokens --level --boxes --box-type"),
	"sr-everyone":    formOf("sr.all queue sr"),
}

// adminForm reads the words of a command as an act and its arguments; ok is false for a command that is not known and for words
// that do not fit it.
func adminForm(command string, operands []string) (act string, args map[string]string, ok bool) {
	if (command == "integrity" || command == "economy" || command == "reward-code") && len(operands) > 0 {
		command = command + " " + operands[0]
		operands = operands[1:]
	}
	f, ok := adminForms[command]
	if !ok {
		return "", nil, false
	}
	args = map[string]string{}
	words, ok := f.takeFlags(operands, args)
	if !ok {
		return "", nil, false
	}
	names := f.names
	switch {
	case f.joined && len(words) > 0:
		words = []string{strings.Join(words, " ")}
	case command == "log" && len(words) == 1 && strings.EqualFold(words[0], "warn"):
		names = []string{"level"}
	}
	if len(words) < f.least || len(words) > len(names) {
		return "", nil, false
	}
	for i, w := range words {
		args[names[i]] = w
	}
	if command == "economy set" && len(args) == 0 {
		return "", nil, false
	}
	if f.set != "" && len(words) > 0 {
		return f.set, args, true
	}
	return f.act, args, true
}

// takeFlags puts the values of the form's flags in args and returns the other words. A form without flags takes every word as it is.
func (f form) takeFlags(operands []string, args map[string]string) (words []string, ok bool) {
	if len(f.flags) == 0 {
		return operands, true
	}
	for i := 0; i < len(operands); i++ {
		flag, isFlag := strings.CutPrefix(operands[i], "--")
		if !isFlag {
			words = append(words, operands[i])
			continue
		}
		name, value, given := strings.Cut(flag, "=")
		if !slices.Contains(f.flags, name) {
			return nil, false
		}
		if !given {
			if i++; i == len(operands) {
				return nil, false
			}
			value = operands[i]
		}
		args[strings.ReplaceAll(name, "-", "_")] = value
	}
	return words, true
}
