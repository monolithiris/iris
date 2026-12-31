// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/srp"
)

// accountWords is what each command of openwatch account takes after the name: want words, and with more also any number after
// them, which are the rest of a text.
var accountWords = map[string]struct {
	want int
	more bool
}{
	"create": {}, "password": {}, "delete": {}, "unban": {}, "unsuspend": {}, "unsilence": {}, "comp-unsuspend": {}, "kick": {}, "avoids": {},
	"ban": {more: true}, "ban-ip": {more: true}, "ban-address": {want: 1}, "unavoid": {more: true},
	"suspend": {1, true}, "silence": {1, true}, "say": {1, true}, "notice": {1, true},
	"comp-suspend": {want: 1}, "letter": {want: 1}, "admin": {want: 1},
	"sr-tank": {want: 1}, "sr-damage": {want: 1}, "sr-support": {want: 1}, "sr-open": {want: 1}, "sr-all": {want: 1},
}

// runAccount is the command openwatch account.
func runAccount(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	usage := func() int {
		fmt.Fprint(stderr, accountUsage)
		return 2
	}
	if isHelp(args) {
		return usage()
	}
	run := adminRun{command: "account", stdout: stdout, stderr: stderr}
	var err error
	if run.paths, err = adminPaths(); err != nil {
		return run.fail(1, err)
	}
	command := args[0]
	words, fromStdin := takePasswordFlag(args[1:])
	if command == "list" {
		if len(words) > 0 {
			return run.fail(2, errors.New("list takes no more words"))
		}
		return run.send("accounts", nil)
	}
	takes, known := accountWords[command]
	if !known || len(words) == 0 || len(words)-1 < takes.want || len(words)-1 > takes.want && !takes.more {
		return usage()
	}
	name, rest := words[0], words[1:]
	if err := accounts.ValidName(name); err != nil {
		return run.fail(2, err)
	}
	act, actArgs := "account."+command, map[string]string{"name": name}
	switch command {
	case "create", "password":
		return run.setVerifier(name, command == "create", fromStdin, stdin)
	case "ban", "ban-ip":
		actArgs["reason"] = strings.Join(rest, " ")
	case "ban-address":
		actArgs["address"] = rest[0]
	case "suspend", "silence":
		actArgs["until"], actArgs["reason"] = rest[0], strings.Join(rest[1:], " ")
	case "comp-suspend":
		actArgs["until"] = rest[0]
	case "sr-tank", "sr-damage", "sr-support", "sr-open", "sr-all":
		act, actArgs["queue"], actArgs["sr"] = "account.sr", strings.TrimPrefix(command, "sr-"), rest[0]
	case "letter":
		actArgs["type"] = rest[0]
	case "say", "notice":
		actArgs["text"] = strings.Join(rest, " ")
	case "unavoid":
		actArgs["player"] = strings.Join(rest, " ")
	case "admin":
		if rest[0] != "on" && rest[0] != "off" {
			return run.fail(2, fmt.Errorf("admin takes on or off, not %q", rest[0]))
		}
		actArgs["on"] = strconv.FormatBool(rest[0] == "on")
	}
	return run.send(act, actArgs)
}

// takePasswordFlag takes --password-stdin out of the words, wherever it stands.
func takePasswordFlag(words []string) (rest []string, fromStdin bool) {
	for _, w := range words {
		if w == "--password-stdin" {
			fromStdin = true
		} else {
			rest = append(rest, w)
		}
	}
	return rest, fromStdin
}

// setVerifier gives an account a password that the server never sees: only its salted verifier is sent.
func (r adminRun) setVerifier(name string, isNew, fromStdin bool, stdin io.Reader) int {
	password, err := readNewPassword(name, fromStdin, stdin, r.stdout)
	if err != nil {
		return r.fail(1, err)
	}
	v, err := srp.NewVerifier(rand.Reader, name, password, srp.DefaultIterations)
	clear(password)
	if err != nil {
		return r.fail(1, err)
	}
	newText := "0"
	if isNew {
		newText = "1"
	}
	return r.send("account.set", map[string]string{"name": name, "new": newText, "salt": hex.EncodeToString(v.Salt),
		"verifier": hex.EncodeToString(v.V), "iterations": strconv.FormatUint(uint64(v.Iterations), 10)})
}

// readNewPassword reads a new password: twice at the console, which must agree, or once from standard input.
func readNewPassword(name string, fromStdin bool, stdin io.Reader, out io.Writer) ([]byte, error) {
	first, err := readPassword(fmt.Sprintf("new password of %q: ", name), fromStdin, stdin, out)
	if err != nil || fromStdin {
		return first, err
	}
	again, err := readPassword("the same again: ", false, stdin, out)
	if err != nil {
		clear(first)
		return nil, err
	}
	same := bytes.Equal(first, again)
	clear(again)
	if !same {
		clear(first)
		return nil, errors.New("the two passwords differ")
	}
	return first, nil
}
