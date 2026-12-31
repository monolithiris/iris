// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openwatch/internal/casc"
	"openwatch/internal/clientprofile"
	"openwatch/internal/launcher"
	"openwatch/internal/logx"
	"openwatch/internal/paths"
	"openwatch/internal/tasks"
)

const clientUsage = `usage: openwatch client prepare [--game PATH] [--out FILE]
       openwatch client status [--file FILE]

  prepare   inspect your locally installed compatible game client executable and local CASC data read-only,
            extracting compatibility metadata into a local profile file (never modifies any game file)
  status    report whether a valid local client profile is present

options:
  --game PATH   path to your compatible game client executable, or the folder containing it
  --out FILE    profile output path (default: local/client_profile.json)
  --file FILE   profile file to inspect for status (default: local/client_profile.json)
`

func runClient(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "prepare" && args[0] != "status") {
		fmt.Fprint(stderr, clientUsage)
		return 2
	}
	sub := args[0]
	fs := flag.NewFlagSet("openwatch client "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(fs.Output(), clientUsage) }
	game := fs.String("game", "", "")
	out := fs.String("out", "", "")
	file := fs.String("file", "", "")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "openwatch client %s: unexpected argument %q\n", sub, fs.Arg(0))
		return 2
	}

	root, err := paths.FindRoot()
	var p paths.Paths
	if err == nil {
		p = paths.New(root)
	}

	defaultProfile := ""
	if p.Local != "" {
		defaultProfile = clientprofile.DefaultPath(p.Local)
	} else if uc, err := clientprofile.UserCachePath(); err == nil {
		defaultProfile = uc
	}

	if sub == "status" {
		target := *file
		if target == "" {
			if env := os.Getenv(clientprofile.EnvProfilePath); env != "" {
				target = env
			} else {
				target = defaultProfile
			}
		}
		prof, err := clientprofile.Load(target)
		if err != nil {
			fmt.Fprintf(stderr, "openwatch client status: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Client profile ready: %s\n", target)
		fmt.Fprintf(stdout, "  executable size: %d bytes\n", prof.Identity.Size)
		fmt.Fprintf(stdout, "  executable sha256: %s\n", prof.Identity.SHA256)
		return 0
	}

	exe, err := launcher.FindExecutable(*game, p.GamePathFile)
	if err != nil {
		fmt.Fprintf(stderr, "openwatch client prepare: %v\n", err)
		return 1
	}
	prof, err := clientprofile.Prepare(exe)
	if err != nil {
		fmt.Fprintf(stderr, "openwatch client prepare: %v\n", err)
		return 1
	}
	target := *out
	if target == "" {
		target = defaultProfile
	}
	if err := clientprofile.Save(target, prof); err != nil {
		fmt.Fprintf(stderr, "openwatch client prepare: %v\n", err)
		return 1
	}
	if *out == "" {
		if p.GamePathFile != "" {
			_ = launcher.Remember(p.GamePathFile, exe)
		}
		// Mirror to user cache path when using a repo-local profile so GUI launcher finds it automatically too.
		if uc, err := clientprofile.UserCachePath(); err == nil && filepath.Clean(uc) != filepath.Clean(target) {
			_ = clientprofile.Save(uc, prof)
		}
	}
	fmt.Fprintf(stdout, "Prepared local client profile: %s\n", target)
	fmt.Fprintf(stdout, "  executable: %s (%d bytes)\n", exe, prof.Identity.Size)
	return 0
}

// ensureClientProfile loads (or prepares from gamePath) the local client profile and applies it to casc,
// jamhandshake, and launcher for the current process.
func ensureClientProfile(gamePath string, p paths.Paths) (clientprofile.Profile, error) {
	resolvedGame := ""
	if gamePath != "" || p.GamePathFile != "" {
		if exe, err := launcher.FindExecutable(gamePath, p.GamePathFile); err == nil {
			resolvedGame = exe
		}
	}
	profilePath := ""
	if p.Local != "" {
		profilePath = clientprofile.DefaultPath(p.Local)
	}
	prof, err := clientprofile.LoadOrPrepare(profilePath, resolvedGame)
	if err != nil {
		return clientprofile.Profile{}, err
	}
	if err := clientprofile.Apply(prof); err != nil {
		return clientprofile.Profile{}, err
	}
	return prof, nil
}

// stringList is a repeatable string option.
type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ",") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

// Client-shared test seams used by join, play, and the GUI launcher.
var (
	// findRoot is where the repository folder is looked for.
	findRoot = paths.FindRoot
	// clientIdentity returns the executable identity the launcher accepts.
	clientIdentity = launcher.DefaultIdentity
	// launchGame starts the game.
	launchGame = func(cfg launcher.Config, log logx.Logger) (*launcher.Game, error) {
		if testing.Testing() {
			return nil, errors.New("a test must replace launchGame: it never starts the real game")
		}
		return (&launcher.Launcher{Sys: launcher.NewSystem(), Log: log}).Launch(cfg)
	}
)

// logFolder is the absolute folder a command's logs go in, made if it is not there. A folder inside the folder of the game
// given, or of the game remembered, is refused before anything is made. A game that cannot be found has no folder to keep
// clear: the command fails on it once its log is open.
func logFolder(dir, game, remembered string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for _, given := range []string{game, ""} {
		if exe, err := launcher.FindExecutable(given, remembered); err == nil {
			if folder := casc.InGameFolder(exe, dir); folder != "" {
				return "", fmt.Errorf("the log folder %s is inside the game's folder %s: nothing may be written there", dir, folder)
			}
		}
	}
	return dir, os.MkdirAll(dir, 0o755)
}

// dllLogName is the name of one game's DLL log, with the time the launch began so that no run's lines mix with another's.
func dllLogName(instance int, at time.Time) string {
	return fmt.Sprintf("dll-game%d-%s.log", instance, at.Format("20060102-150405"))
}

func clientDLLPath(dll string) (string, error) {
	if dll != "" {
		return dll, nil
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(self), "openwatch.dll"), nil
}

// waitForGame waits for the game to end; an interrupt of this program ends the game first.
func waitForGame(game *launcher.Game, log logx.Logger, notice joinNotice) int {
	defer game.Process.Close()
	type result struct {
		code   uint32
		exited bool
		err    error
	}
	done := make(chan result, 1)
	go func() {
		var r result
		if err := tasks.Run(log, "the wait for the game", func() error {
			r.code, r.exited, r.err = game.Process.Wait(-1)
			return nil
		}); err != nil {
			r.err = err
		}
		done <- r
	}()
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	defer signal.Stop(interrupt)
	var r result
	select {
	case r = <-done:
	case <-interrupt:
		log.Infof("Interrupted: ending the game (process %d).", game.PID)
		if err := game.Process.Kill(); err != nil {
			log.Warnf("The game could not be ended: %v", err)
		}
		r = <-done
	}
	if r.err != nil || !r.exited {
		log.Warnf("The game's end could not be read: %v", r.err)
		return 1
	}
	if notice != nil {
		notice(gameExited, r.code)
	}
	log.Infof("The game ended with code %d.", r.code)
	return 0
}
