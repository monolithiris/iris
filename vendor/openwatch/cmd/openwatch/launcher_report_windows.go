// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owclient

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"openwatch/internal/fileutil"
	"openwatch/internal/version"
)

const reportName = "last-login-report.txt"

// Events can arrive from either listener while the game is starting or closing.
type loginReport struct {
	mu                                             sync.Mutex
	start                                          time.Time
	timer                                          *time.Timer
	text                                           strings.Builder
	started, dial, requested, opened, exited, done bool
	code                                           uint32
	notify                                         func(string, string)
}

func newLoginReport(args, tunnel bool, notify func(string, string)) *loginReport {
	r := &loginReport{start: time.Now(), notify: notify}
	osInfo := windows.RtlGetVersion()
	fmt.Fprintf(&r.text, "OpenWatch login report 1\nBuild %s\nWindows build %d\nStart %s\nCustom arguments: %t\nSSH: %t\n",
		version.Commit, osInfo.BuildNumber, r.start.UTC().Format(time.RFC3339), args, tunnel)
	r.add("Launcher signed in. Checking the game files.")
	return r
}

func (r *loginReport) add(line string) {
	if r.text.Len() < 4096 {
		fmt.Fprintf(&r.text, "+%.3fs  %s\n", time.Since(r.start).Seconds(), line)
	}
	r.notify(line, r.text.String())
}

func (r *loginReport) note(step joinStep, code uint32) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.done || r.exited {
		return
	}
	switch step {
	case gameVerified:
		r.add("Game executable verified.")
	case routeSelected:
		r.add("Game route selected.")
	case routeNoReply:
		r.add("No reply to the UDP route check.")
	case routePortBusy:
		r.add("The local UDP port was unavailable.")
	case routeDirect:
		r.add("Using the direct game route.")
	case startingGame:
		r.add("Starting the game.")
	case gameStarted:
		r.started = true
		r.add("Game started.")
		r.timer = time.AfterFunc(15*time.Second, r.waiting)
	case dialRefused:
		r.add("A local connection was refused.")
	case localDial:
		r.dial = true
		r.add("The game contacted the launcher.")
	case localClosed:
		if !r.opened {
			r.add("Local connection closed. " + r.stage())
		} else {
			r.add("Local game connection closed.")
		}
	case channelRequested:
		r.requested = true
		r.add("Opening a game channel to the server.")
	case channelFailed:
		r.add("The game channel could not be opened.")
	case channelOpened:
		r.opened = true
		r.add("Game channel opened. Check the game for login status.")
	case channelClosed:
		r.add("A game channel closed.")
	case gameExited:
		r.exited = true
		r.code = code
		r.add(fmt.Sprintf("Game exit code %d.", code))
	}
}

func (r *loginReport) stage() string {
	switch {
	case r.opened:
		return "A game channel opened."
	case r.requested:
		return "The game requested a server channel but none opened."
	case r.dial:
		return "The game contacted the launcher but no game channel was requested."
	case r.started:
		return "The launcher received no connection from the game."
	default:
		return "The game did not start."
	}
}

func (r *loginReport) waiting() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.done && !r.exited && !r.opened && r.started {
		r.add("Still waiting after 15s. " + r.stage())
	}
}

// Read only aggregate counters from the end of this run's log.
var streamTotals = regexp.MustCompile("relay streams ([0-9]{1,10}) of ([0-9]{1,10}) swapped, sends ([0-9]{1,12}), receives ([0-9]{1,12}), bytes out ([0-9]{1,15}) in ([0-9]{1,15}), pipe errors ([0-9]{1,10}), closes by the server ([0-9]{1,10}), scans ([0-9]{1,12}) after ([0-9]{1,10}) dials")

var regionSample = regexp.MustCompile("relay: scan [0-9]+ read [0-9]+ MB in ([0-9]{1,10}) regions")

func lastStreamTotals(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return ""
	}
	const limit = 65536
	buf := make([]byte, min(int64(limit), st.Size()))
	if _, err = f.ReadAt(buf, st.Size()-int64(len(buf))); err != nil {
		return ""
	}
	var lines []string
	if samples := regionSample.FindAllSubmatch(buf, -1); len(samples) > 0 {
		empty := 0
		for _, sample := range samples {
			if string(sample[1]) == "0" {
				empty++
			}
		}
		lines = append(lines, fmt.Sprintf("Checks reporting zero regions in log sample: %d/%d.", empty, len(samples)))
	}
	matches := streamTotals.FindAllSubmatch(buf, -1)
	if len(matches) > 0 {
		m := matches[len(matches)-1]
		lines = append(lines, fmt.Sprintf("Last sample: %s/%s streams, %s sends, %s receives, %s bytes out, %s in, %s pipe errors, %s server closes, %s checks, local dials: %s.", m[1], m[2], m[3], m[4], m[5], m[6], m[7], m[8], m[9], m[10]))
	}
	return strings.Join(lines, "\n")
}

func (r *loginReport) finish(base, logPath string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.done = true
	if r.timer != nil {
		r.timer.Stop()
	}
	if r.started && logPath != "" {
		if line := lastStreamTotals(logPath); line != "" {
			fmt.Fprintln(&r.text, line)
		}
	}
	summary := r.stage()
	if r.exited {
		summary = fmt.Sprintf("Game closed (code %d). %s", r.code, summary)
	} else if r.started {
		summary = "Game exit code unavailable. " + summary
	}
	fmt.Fprintln(&r.text, "Result: "+summary)
	if err := fileutil.WriteAtomic(filepath.Join(base, reportName), []byte(r.text.String()), 0600); err != nil {
		summary += " Report not saved. Use Copy report."
	}
	r.notify(summary, r.text.String())
	return summary
}
