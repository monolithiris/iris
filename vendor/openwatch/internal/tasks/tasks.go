// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package tasks owns the background goroutines of a long-lived part of the server: it counts them, logs the error
// one ends with and lets shutdown wait for them. It also contains a panic in them, so that a defect in one unit of
// work ends that unit and not the process. It is a leaf package (only logx).
package tasks

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"openwatch/internal/logx"
)

// Group runs goroutines and waits for them. The zero value works; Log may be nil (errors are then dropped).
type Group struct {
	Log logx.Logger
	wg  sync.WaitGroup
}

// Go runs f on its own goroutine. A non-nil error f returns is logged as a warning, tagged with name; a panic in f is
// logged as the error f stopped with, and ends only f.
func (g *Group) Go(name string, f func() error) {
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		var err error
		if Contain(g.Log, name, func() { err = f() }) {
			return
		}
		if err != nil && g.Log != nil {
			g.Log.Warnf("[!] %s stopped: %v", name, err)
		}
	}()
}

// Wait waits for every goroutine to return, for at most grace. It reports false when some are still running.
func (g *Group) Wait(grace time.Duration) bool {
	done := make(chan struct{})
	go func() { g.wg.Wait(); close(done) }()
	t := time.NewTimer(grace)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

// Warner is where a contained panic is reported. A logx.Logger is one, and so is a lobby session.
type Warner interface {
	Warnf(format string, args ...any)
}

// Panic is the error of a unit of work that panicked.
type Panic struct {
	Value any    // what was passed to panic
	Stack string // where it was raised, as Stack gives it
}

// Error is "panic: " and the value's text when it is an error or a string, else its type: no other value is printed,
// and no text longer than maxText bytes, so that a panic cannot carry a client's data into the log.
func (p *Panic) Error() string { return "panic: " + describe(p.Value) }

const (
	maxText    = 200 // the longest text of a panic's value
	stackDepth = 24  // how many calls Stack gives
)

func describe(v any) string {
	var text string
	switch v := v.(type) {
	case error:
		text = fmt.Sprint(v) // fmt survives an Error method that panics
	case string:
		text = v
	default:
		return fmt.Sprintf("%T", v)
	}
	if len(text) > maxText {
		text = text[:maxText] + "..."
	}
	return strings.ToValidUTF8(text, "?")
}

// Run calls f. A panic in f is recovered, logged to log once, with name and the stack, and returned as a *Panic;
// otherwise Run returns f's error. A nil log logs nothing. A fatal error of the runtime (a map written by two
// goroutines, no memory) is not a panic and is not contained.
func Run(log Warner, name string, f func() error) (err error) {
	defer func() {
		if v := recover(); v != nil {
			p := &Panic{Value: v, Stack: Stack()}
			if log != nil {
				log.Warnf("[!] %s stopped: %v\n%s", name, p, p.Stack)
			}
			err = p
		}
	}()
	return f()
}

// Contain runs f, which has no error to return: a panic in it is logged as Run does and ends f, and the caller goes
// on. It reports whether f panicked.
func Contain(log Warner, name string, f func()) (panicked bool) {
	return Run(log, name, func() error { f(); return nil }) != nil
}

// Stack is where the panic being recovered was raised and the calls above that, one "function (file.go:line)" a line,
// without argument values (they can hold keys) and without directories (they name the user). Call it in the deferred
// function that recovers.
func Stack() string {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs)])
	var calls []runtime.Frame
	for more := true; more; {
		var f runtime.Frame
		f, more = frames.Next()
		calls = append(calls, f)
	}
	// The calls up to runtime.gopanic and the runtime's own that follow are the panic's; the stack starts after them.
	start := 0
	for i, f := range calls {
		if f.Function == "runtime.gopanic" {
			start = i + 1
			for start < len(calls) && strings.HasPrefix(calls[start].Function, "runtime.") {
				start++
			}
			break
		}
	}
	var lines []string
	for _, f := range calls[start:] {
		if f.Function == "runtime.goexit" {
			break
		}
		if len(lines) == stackDepth {
			lines = append(lines, "  ...")
			break
		}
		lines = append(lines, fmt.Sprintf("  %s (%s:%d)", f.Function, filepath.Base(f.File), f.Line))
	}
	return strings.Join(lines, "\n")
}
