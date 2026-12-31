// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owclient

package main

import (
	"reflect"
	"testing"

	"openwatch/internal/signon"
)

func TestLauncherGameArgumentsPassTextVoiceAndQuotedValues(t *testing.T) {
	raw := "--tank_Locale ruRU --tank_AudioLocale=enUS\n--name \"A B\""
	extra, err := launcherGameArgs(raw)
	if err != nil {
		t.Fatal(err)
	}
	options, err := parseJoin(append([]string{"127.0.0.1", "--account", "Player"}, extra...), t.Output())
	if err != nil {
		t.Fatal(err)
	}
	config, err := options.joinConfig("client.exe", "openwatch.dll", "", "enUS", signon.Welcome{Lobby: "127.0.0.1:1119", Game: "127.0.0.1:21120"})
	if err != nil {
		t.Fatal(err)
	}
	args, err := config.Arguments()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--tank_Locale", "ruRU", "--tank_AudioLocale=enUS", "--name", "A B"}
	if !reflect.DeepEqual(args[1:], want) {
		t.Fatalf("game args = %q, want %q", args, want)
	}
}

func TestLauncherGameArgumentsRejectAnUnclosedQuote(t *testing.T) {
	if _, err := launcherGameArgs("--name \"missing"); err == nil {
		t.Fatal("accepted an unclosed quote")
	}
}

func TestLauncherGameArgumentsStripLeadingExecutable(t *testing.T) {
	got, err := launcherGameArgs(`GameClient.exe --windowed --name "A B"`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--game-arg=--windowed", "--game-arg=--name", "--game-arg=A B"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %q, want %q", got, want)
	}
}
