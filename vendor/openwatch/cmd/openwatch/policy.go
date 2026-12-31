// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"openwatch/internal/casc"
	"openwatch/internal/cleanpolicy"
	"openwatch/internal/paths"
)

const policyUsage = `usage: openwatch policy make <install> [--out FILE] [--optional PATH]
       openwatch policy check <install> [--policy FILE]

  make    make the clean-install policy of a game install: every exe/dll and the data archives by SHA-256, optional
          files named with --optional, no stray executables allowed. Writes it to FILE (to use it, as the server's
          local/clean_policy.json) or prints it. Make it from a CLEAN install of the version players have: a policy
          made from an install with dumps or tools in it requires those files and locks every clean player out.
          Hashing reads the whole install (about 28 GB, tens of seconds to minutes).
  check   check a game install against a policy, as the launcher does, and list the differences; exit 1 if it is
          not clean.

  <install>        the game's folder (the one holding data\casc), or its compatible game client executable
  --out FILE       where make writes the policy (default: printed)
  --optional PATH  optional relative file path inside the install to allow if present (repeatable)
  --policy FILE    the policy check reads (default: the server's local/clean_policy.json)
`

// runPolicy makes and checks clean-install policies (internal/cleanpolicy).
func runPolicy(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "make" && args[0] != "check") {
		fmt.Fprint(stderr, policyUsage)
		return 2
	}
	cmd := args[0]
	fs := flag.NewFlagSet("openwatch policy "+cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(fs.Output(), policyUsage) }
	out := fs.String("out", "", "")
	file := fs.String("policy", "", "")
	var optional stringList
	fs.Var(&optional, "optional", "")
	// The install may come before or after the flags.
	var rest []string
	for a := args[1:]; ; {
		if err := fs.Parse(a); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		if fs.NArg() == 0 {
			break
		}
		rest, a = append(rest, fs.Arg(0)), fs.Args()[1:]
	}
	if len(rest) != 1 {
		fmt.Fprintf(stderr, "openwatch policy %s: want one install folder\n\n%s", cmd, policyUsage)
		return 2
	}
	if (cmd == "make" && *file != "") || (cmd == "check" && (*out != "" || len(optional) > 0)) {
		fmt.Fprint(stderr, policyUsage)
		return 2
	}
	root, err := installRoot(rest[0])
	if err != nil {
		fmt.Fprintf(stderr, "openwatch policy %s: %v\n", cmd, err)
		return 1
	}
	if cmd == "make" {
		p, err := cleanpolicy.GenerateWithOptional(root, optional)
		if err != nil {
			fmt.Fprintf(stderr, "openwatch policy make: %v\n", err)
			return 1
		}
		raw, _ := json.MarshalIndent(p, "", " ")
		raw = append(raw, '\n')
		if *out == "" {
			stdout.Write(raw)
			return 0
		}
		if err := os.WriteFile(*out, raw, 0o644); err != nil {
			fmt.Fprintf(stderr, "openwatch policy make: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "wrote %s: build %s, %d code, %d data by hash, %d optional\n", *out, p.Build, len(p.Code), len(p.DataFiles), len(p.Optional))
		return 0
	}
	if *file == "" {
		top, err := paths.FindRoot()
		if err != nil {
			fmt.Fprintln(stderr, "openwatch policy check:", err)
			return 1
		}
		*file = filepath.Join(paths.New(top).Local, cleanpolicy.FileName)
	}
	p, err := cleanpolicy.Read(*file)
	if err != nil {
		fmt.Fprintln(stderr, "openwatch policy check:", err)
		return 1
	}
	diffs, err := cleanpolicy.Verify(root, p)
	if err != nil {
		fmt.Fprintln(stderr, "openwatch policy check:", err)
		return 1
	}
	for _, d := range diffs {
		fmt.Fprintln(stdout, d)
	}
	if len(diffs) > 0 {
		fmt.Fprintf(stdout, "not clean: %d difference(s) from %s\n", len(diffs), *file)
		if dataOnly(diffs) {
			fmt.Fprintln(stdout, "only the game's data files differ from the clean-install policy")
		}
		return 1
	}
	fmt.Fprintf(stdout, "clean: %s matches %s\n", root, *file)
	return 0
}

// dataOnly reports whether every difference is about the storage's data files (data/casc/data), none about code.
func dataOnly(diffs []string) bool {
	for _, d := range diffs {
		if !strings.Contains(d, " data/casc/data/") {
			return false
		}
	}
	return true
}

// installRoot is the game install's root of a folder or of a file inside it (its game client executable).
func installRoot(arg string) (string, error) {
	abs, err := filepath.Abs(arg)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(abs); err != nil {
		return "", err
	} else if info.IsDir() {
		abs = filepath.Join(abs, "client.exe") // GameRoot starts at the file's folder
	}
	return casc.GameRoot(abs)
}
