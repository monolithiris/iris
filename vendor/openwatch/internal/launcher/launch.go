// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package launcher

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"openwatch/internal/logx"
)

const (
	bnetOption   = "--BNetServer="
	localeOption = "--tank_Locale="
	// SecondGameArgument keeps a second game from taking the screen from the first in exclusive fullscreen. The client only
	// masks that mode while it runs; the display setting it saves stays as it was.
	SecondGameArgument = "--tank_NoFullScreen=1"
	// DefaultTimeout is how long the DLL may take to load and to start.
	DefaultTimeout = 20 * time.Second
)

// startExport is the DLL's start function.
const startExport = "OwStart"

// Config is one game to start.
type Config struct {
	Game                    string          // path to the client executable
	Client                  Identity        // expected client executable identity; zero falls back to Identity or DefaultIdentity
	Identity                Identity        // alias for Client; zero falls back to Client or DefaultIdentity
	RelayBuild              RelayBuildSpec  // runtime relay build spec; zero falls back to Request.RelayBuild or DefaultRelayBuild
	WardenBuild             WardenBuildSpec // optional runtime Warden guard spec; zero falls back to Request.WardenBuild or DefaultWardenBuild
	DisableSettingsRedirect bool            // when false (default), enables pure Win32 API settings redirection in the DLL
	DLL                     string          // the DLL to load
	Bnet                    string          // host:port the client is told to dial for sign-in
	Locale                  string          // LocaleAuto, LocaleNone or a language code
	SystemLocale            string          // the Windows user's language as a game code, "" when unknown
	Second                  bool            // a second game of this PC
	Request                 Request
	Extra                   []string // more arguments for the game, after the others
	Timeout                 time.Duration
	CheckOnly               bool // do everything but let the game run: end it instead

	// BeforeRun, when set, is called with the game's process id once the policy is in force and before the game is let run,
	// so that the caller can tell its server which game this is. An error ends the game before it ran. It is not called
	// for a CheckOnly launch.
	BeforeRun func(pid int) error

	// changeBlock lets a test damage the request block before it is written into the game.
	changeBlock func([]byte) []byte
}

// Arguments are the command line arguments of the game, after its name.
func (c Config) Arguments() ([]string, error) {
	if c.Bnet == "" {
		return nil, errors.New("no sign-in address for the game")
	}
	args := []string{bnetOption + c.Bnet}
	if c.Second {
		args = append(args, SecondGameArgument)
	}
	locale, err := GameLocale(c.Game, c.Locale, c.SystemLocale)
	if err != nil {
		return nil, err
	}
	if locale != "" {
		args = append(args, localeOption+locale)
	}
	return append(args, c.Extra...), nil
}

// Game is a game that was started.
type Game struct {
	Process Process
	PID     int
	Answer  Answer
	Ended   bool // CheckOnly: the game was ended before it ran
}

// Launcher starts games.
type Launcher struct {
	Sys System
	Log logx.Logger // nil for none
}

type quiet struct{}

func (quiet) Infof(string, ...any) {}
func (quiet) Warnf(string, ...any) {}

func (l *Launcher) logger() logx.Logger {
	if l.Log == nil {
		return quiet{}
	}
	return l.Log
}

// Launch starts the game and lets it run only when the DLL reports the network policy in force. It checks the
// executable first, writes nothing under the game's folder, and makes no modifications to the game's image in memory.
// On any failure after the game was started, the game is ended before it ran, and the error says why.
func (l *Launcher) Launch(cfg Config) (game *Game, err error) {
	log := l.logger()
	client := cfg.Client
	if client.Size == 0 && client.SHA256 == "" {
		client = cfg.Identity
	}
	if client.Size == 0 && client.SHA256 == "" {
		client = DefaultIdentity()
	}
	if err := CheckExecutable(cfg.Game, client); err != nil {
		return nil, err
	}
	request := cfg.Request
	relay := cfg.RelayBuild
	if !relay.Valid() {
		relay = request.RelayBuild
	}
	if !relay.Valid() {
		relay = DefaultRelayBuild()
	}
	if request.RelayPort > 0 && !relay.Valid() {
		return nil, errors.New("client profile is not prepared: run 'openwatch client prepare --game <path>'")
	}
	if relay.Valid() {
		request.RelayBuild = relay
	}
	warden := cfg.WardenBuild
	if !warden.Valid() {
		warden = request.WardenBuild
	}
	if !warden.Valid() {
		warden = DefaultWardenBuild()
	}
	if warden.Valid() {
		request.WardenBuild = warden
	}
	if !cfg.DisableSettingsRedirect {
		request.SettingsRedirect = true
	}

	dll, err := filepath.Abs(cfg.DLL)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(dll); err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("the DLL %s is not there: build it with tools/build.py", dll)
	}
	entry, err := ExportRVA(dll, startExport)
	if err != nil {
		return nil, err
	}
	block, err := request.Block()
	if err != nil {
		return nil, err
	}
	if cfg.changeBlock != nil {
		block = cfg.changeBlock(block)
	}
	args, err := cfg.Arguments()
	if err != nil {
		return nil, err
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}

	process, err := l.Sys.Start(cfg.Game, args, filepath.Dir(cfg.Game))
	if err != nil {
		return nil, fmt.Errorf("the game could not be started: %w", err)
	}
	defer func() {
		if err != nil {
			if killed := process.Kill(); killed != nil {
				log.Warnf("The game (PID %d) could not be ended: %v", process.PID(), killed)
			}
			_ = process.Close()
		}
	}()
	log.Infof("Game %d started, suspended (PID %d).", cfg.Request.Instance, process.PID())
	if reporter, ok := process.(jobReporter); ok {
		if jobErr := reporter.JobError(); jobErr != nil {
			log.Warnf("The game is not tied to the launcher, so it outlives the launcher if that is killed: %v", jobErr)
		}
	}

	module, err := process.LoadLibrary(dll, timeout)
	if err != nil {
		return nil, fmt.Errorf("the DLL could not be loaded into the game: %w", err)
	}
	log.Infof("The DLL is loaded into the game at 0x%X.", module)
	address, err := process.Alloc(len(block))
	if err != nil {
		return nil, fmt.Errorf("no room in the game for the DLL's request: %w", err)
	}
	if err = process.WriteMemory(address, block); err != nil {
		return nil, fmt.Errorf("the DLL's request could not be written: %w", err)
	}
	exit, err := process.Call(module+uint64(entry), address, timeout)
	if err != nil {
		return nil, fmt.Errorf("the DLL's start function did not finish: %w", err)
	}
	raw, readErr := process.ReadMemory(address+uint64(len(block)-answerSize), answerSize)
	var answer Answer
	answered := false
	if readErr == nil {
		var parseErr error
		answer, parseErr = ParseAnswer(raw)
		answered = parseErr == nil && answer.Magic == answerMagic
	}
	if exit != StatusOK {
		if answered {
			err = fmt.Errorf("the DLL did not start: %s (status 0x%X, detail %d, %d of %d hooks installed); the game was not run",
				StatusText(exit), exit, answer.Detail, answer.HooksInstalled, answer.HooksExpected)
		} else {
			err = fmt.Errorf("the DLL did not start: %s (status 0x%X); the game was not run", StatusText(exit), exit)
		}
		return nil, err
	}
	switch {
	case readErr != nil:
		err = fmt.Errorf("the DLL's answer could not be read: %w; the game was not run", readErr)
	case !answered:
		err = errors.New("the DLL started but its answer is not one: the game was not run")
	case answer.ABI != ABI:
		err = fmt.Errorf("the DLL speaks version %d of the start protocol, not %d: the game was not run", answer.ABI, ABI)
	case answer.Status != StatusOK:
		err = fmt.Errorf("the DLL's answer says %s: the game was not run", StatusText(answer.Status))
	case answer.PolicyInstalled != 1 || answer.HooksExpected == 0 || answer.HooksInstalled != answer.HooksExpected:
		err = fmt.Errorf("the network policy is not in force (%d of %d hooks): the game was not run", answer.HooksInstalled, answer.HooksExpected)
	case answer.HooksExpected < PolicyHooks:
		err = fmt.Errorf("the DLL's policy has %d hooks, fewer than the policy's %d: the game was not run", answer.HooksExpected, PolicyHooks)
	}
	if err != nil {
		return nil, err
	}
	log.Infof("The network policy is in force (%d hooks). The relay is %s. DLL built from %s.", answer.HooksInstalled,
		RelayText(answer.RelayState), answer.Commit)
	if answer.RelayState == RelayMismatch {
		log.Warnf("The relay left this game alone because it is not the build it is made for; the DLL's log says which value differs.")
	}

	if cfg.CheckOnly {
		if err = process.Kill(); err != nil {
			return nil, err
		}
		_ = process.Close()
		log.Infof("Check only: the game was ended before it ran.")
		return &Game{PID: process.PID(), Answer: answer, Ended: true}, nil
	}
	if cfg.BeforeRun != nil {
		if err = cfg.BeforeRun(process.PID()); err != nil {
			err = fmt.Errorf("the game was not run: %w", err)
			return nil, err
		}
	}
	if err = process.Resume(); err != nil {
		return nil, fmt.Errorf("the game could not be let run: %w", err)
	}
	log.Infof("The game runs.")
	return &Game{Process: process, PID: process.PID(), Answer: answer}, nil
}
