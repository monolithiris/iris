// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	_ "time/tzdata"

	"openwatch/internal/launcher"
	"openwatch/internal/paths"
)

const (
	dockerAppDir    = "/app"
	dockerConfigDir = "/config"
)

var dockerStateDirs = []string{"local", "profiles", "logs", "addons"}

// runDockerEntry prepares /config inside the scratch container, points OPENWATCH_CONFIG_DIR at it
// (so --read-only rootfs and atomic file renames work without root symlinks), and runs the server or command.
func runDockerEntry(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return dockerInit(ctx, dockerAppDir, dockerConfigDir, os.Getenv, os.Setenv, args, func(cmdArgs []string) int {
		return run(cmdArgs, stdout, stderr)
	}, stderr)
}

func dockerInit(_ context.Context, appDir, cfgDir string, getenv func(string) string, setenv func(string, string) error, args []string, execFn func([]string) int, stderr io.Writer) int {
	for _, name := range dockerStateDirs {
		target := filepath.Join(cfgDir, name)
		mode := os.FileMode(0o755)
		if name == "local" {
			mode = 0o700
		}
		if err := os.MkdirAll(target, mode); err != nil {
			fmt.Fprintf(stderr, "openwatch: %v\n", err)
			return 1
		}
	}
	if err := setenv(paths.ConfigDirEnv, cfgDir); err != nil {
		fmt.Fprintf(stderr, "openwatch: %v\n", err)
		return 1
	}
	if err := os.Chdir(appDir); err != nil {
		fmt.Fprintf(stderr, "openwatch: %v\n", err)
		return 1
	}
	if len(args) > 0 {
		return execFn(args)
	}
	sourceURL := getenv("SOURCE_URL")
	if sourceURL == "" {
		fmt.Fprintln(stderr, "openwatch: set SOURCE_URL, or pass a command (e.g. serve --pack /pack)")
		return 2
	}
	account := getenv("ACCOUNT")
	if account == "" {
		account = "host"
	}
	game := getenv("GAME")
	pack := getenv("PACK")
	if pack == "" && game == "" {
		game = "/game"
	}
	if game != "" {
		if info, err := os.Stat(game); err == nil && info.IsDir() {
			resolved, findErr := launcher.FindExecutable(game, "")
			if findErr != nil {
				fmt.Fprintf(stderr, "openwatch: %v (mount the game client folder at /game, set GAME to the executable path, or set PACK)\n", findErr)
				return 1
			}
			game = resolved
		}
	}
	cmdArgs := []string{"host", "--source-url", sourceURL, "--account", account}
	if bind := getenv("BIND"); bind != "" {
		cmdArgs = append(cmdArgs, "--bind", bind)
	}
	if pack != "" {
		cmdArgs = append(cmdArgs, "--pack", pack)
	}
	if game != "" {
		cmdArgs = append(cmdArgs, "--game", game)
	}
	if getenv("NO_REPLAYS") == "1" {
		cmdArgs = append(cmdArgs, "--no-replays")
	}
	if maxRAM := getenv("MAX_RAM"); maxRAM != "" {
		cmdArgs = append(cmdArgs, "--max-ram", maxRAM)
	}
	if maxMatches := getenv("MAX_MATCHES"); maxMatches != "" {
		cmdArgs = append(cmdArgs, "--max-matches", maxMatches)
	}
	return execFn(cmdArgs)
}
