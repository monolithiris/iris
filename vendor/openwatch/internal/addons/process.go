// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package addons

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

// outputGrace is how long the output of a program that ended is still read: a child of it may hold the pipe open.
const outputGrace = 2 * time.Second

// environment is what a program gets of this process's variables. The rest, such as a token or a key, stays out.
func environment() []string {
	out := []string{}
	for _, v := range os.Environ() {
		name, _, _ := strings.Cut(v, "=")
		if slices.ContainsFunc(passedOn, func(p string) bool { return sameVariable(p, name) }) {
			out = append(out, v)
		}
	}
	return out
}

var wordRule = regexp.MustCompile(`\{[a-z][a-z0-9_]*\}`)

// fill replaces each {word} of the arguments by its value, once. A word with no value is an error.
func fill(args []string, words map[string]string) ([]string, error) {
	var unknown error
	out := make([]string, len(args))
	for i, arg := range args {
		out[i] = wordRule.ReplaceAllStringFunc(arg, func(m string) string {
			value := words[m[1:len(m)-1]]
			if value == "" && unknown == nil {
				var known []string
				for _, w := range slices.Sorted(maps.Keys(words)) {
					if words[w] != "" {
						known = append(known, "{"+w+"}")
					}
				}
				unknown = fmt.Errorf("the argument %q: %s has no value here (known: %s)", arg, m, strings.Join(known, ", "))
			}
			return value
		})
	}
	return out, unknown
}

// hookOutput is the end of what a hook printed.
type hookOutput struct{ all, stderr tail }

// runHook runs one hook of an add-on to its end. folder is where its program is looked for and what it runs in. The output is
// there also when the hook failed.
func (l *Launcher) runHook(name, kind string, h *Hook, folder string, words map[string]string) (*hookOutput, error) {
	out := &hookOutput{}
	fail := func(err error) (*hookOutput, error) {
		return out, fmt.Errorf("the %s program of the add-on %s: %w", kind, name, err)
	}
	limit, err := h.timeout()
	if err != nil {
		return fail(err)
	}
	exe, err := fileIn(folder, h.Command)
	if err != nil {
		return fail(err)
	}
	args, err := fill(h.Args, words)
	if err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	prefix := fmt.Sprintf("[addon %s %s] ", name, kind)
	stdout, stderr := &lineLog{log: l.cfg.Log, prefix: prefix}, &lineLog{log: l.cfg.Log, prefix: prefix}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir, cmd.Env = folder, environment()
	cmd.Stdout, cmd.Stderr = io.MultiWriter(stdout, &out.all), io.MultiWriter(stderr, &out.all, &out.stderr)
	cmd.WaitDelay = outputGrace
	ownGroup(cmd)
	job, err := newJob()
	if err != nil {
		l.cfg.Log.Warnf("[addons] the %s program of %s runs without a job object, so what it starts may outlive it: %v", kind, name, err)
	}
	defer job.close()
	cmd.Cancel = func() error {
		job.close()
		killGroup(cmd.Process)
		return nil
	}
	if err := cmd.Start(); err != nil {
		return fail(err)
	}
	if job != nil {
		if err := job.add(cmd.Process); err != nil {
			l.cfg.Log.Warnf("[addons] the %s program of %s is not in its job object, so what it starts may outlive it: %v", kind, name, err)
		}
	}
	err = cmd.Wait()
	sweepGroup(cmd.Process.Pid)
	stdout.flush()
	stderr.flush()
	switch {
	case err == nil:
		return out, nil
	case ctx.Err() != nil:
		return fail(fmt.Errorf("it did not end within %v and was ended", limit))
	case errors.Is(err, exec.ErrWaitDelay):
		return fail(errors.New("it ended, but something it started kept its output open"))
	}
	return fail(err)
}
