// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package addons

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// program is a started add-on.
type program struct {
	cmd   *exec.Cmd
	stdin io.Closer
	done  chan struct{} // closed once it has ended and that is logged

	mu    sync.Mutex
	asked bool   // the core asked for the end
	ended string // how it ended, "" while it runs
}

func (p *program) running() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ended == ""
}

// Start starts every enabled add-on, in the order of addons.json. One that cannot start is logged and the others go on.
func (l *Launcher) Start() {
	l.mu.Lock()
	defer l.mu.Unlock()
	list, err := l.readEnabled()
	if err != nil {
		l.cfg.Log.Warnf("[addons] no add-on is started: %v", err)
		return
	}
	for _, e := range list {
		if err := l.startLocked(e); err != nil {
			l.cfg.Log.Warnf("[addons] %s is not started: %v", e.Name, err)
		}
	}
}

func (l *Launcher) startLocked(e Entry) error {
	if l.stopped {
		return errStopped
	}
	if l.programs[e.Name].running() {
		return nil
	}
	a, err := l.accept(e.Name)
	if err != nil || a.exe == "" {
		return err
	}
	args := a.Args
	if len(e.Args) > 0 {
		args = e.Args
	}
	words := map[string]string{}
	maps.Copy(words, l.cfg.Values)
	words["gamedata"] = l.gameData(a)
	if args, err = fill(args, words); err != nil {
		return err
	}
	if a.Admin == nil || *a.Admin {
		if l.cfg.AdminFile == "" {
			return errors.New("the server's admin address file is not known")
		}
		admin, err := filepath.Abs(l.cfg.AdminFile)
		if err != nil {
			return err
		}
		args = append([]string{"--admin", admin}, args...)
	}
	prefix := fmt.Sprintf("[addon %s] ", e.Name)
	stdout, stderr := &lineLog{log: l.cfg.Log, prefix: prefix}, &lineLog{log: l.cfg.Log, prefix: prefix}
	cmd := exec.Command(a.exe, args...)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = a.base(), environment(), stdout, stderr, outputGrace
	ownGroup(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if !l.jobTried {
		l.jobTried = true
		if l.job, err = newJob(); err != nil {
			l.cfg.Log.Warnf("[addons] there is no job object, so an add-on may outlive a server that is killed: %v", err)
		}
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	if l.job != nil {
		if err := l.job.add(cmd.Process); err != nil {
			l.cfg.Log.Warnf("[addons] %s is not in the job object, so it may outlive a server that is killed: %v", e.Name, err)
		}
	}
	p := &program{cmd: cmd, stdin: stdin, done: make(chan struct{})}
	l.programs[e.Name] = p
	l.cfg.Log.Infof("[addons] %s started (process %d)", e.Name, cmd.Process.Pid)
	go func() {
		defer close(p.done)
		err := cmd.Wait()
		stdout.flush()
		stderr.flush()
		how := "an unknown end"
		if cmd.ProcessState != nil {
			how = cmd.ProcessState.String()
		} else if err != nil {
			how = err.Error()
		}
		// Marked first: who reads the line below and asks for the list must not see the program run.
		p.mu.Lock()
		p.ended = how
		asked := p.asked
		p.mu.Unlock()
		if asked {
			l.cfg.Log.Infof("[addons] %s stopped (%s)", e.Name, how)
		} else {
			l.cfg.Log.Warnf("[addons] %s ended by itself (%s); it is not started again", e.Name, how)
		}
	}()
	return nil
}

// stop asks the program to end, by closing its standard input, and kills it when it does not.
func (p *program) stop() {
	if !p.running() {
		return
	}
	p.mu.Lock()
	p.asked = true
	p.mu.Unlock()
	p.stdin.Close()
	interrupt(p.cmd.Process)
	select {
	case <-p.done:
	case <-time.After(stopGrace):
		killGroup(p.cmd.Process)
		<-p.done
	}
	sweepGroup(p.cmd.Process.Pid)
}

// Stop ends all programs and lets none start any more.
func (l *Launcher) Stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stopped = true
	var wg sync.WaitGroup
	for _, p := range l.programs {
		wg.Go(p.stop)
	}
	wg.Wait()
	l.job.close()
	l.job = nil
}
