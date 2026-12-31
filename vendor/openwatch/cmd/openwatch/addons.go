// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"fmt"
	"io"
	"path/filepath"

	"openwatch/internal/addons"
	"openwatch/internal/app"
	"openwatch/internal/launcher"
	"openwatch/internal/logx"
	"openwatch/internal/paths"
)

const addonsUsage = `usage: openwatch addons
       openwatch addons on|off NAME

  (nothing)    list the add-ons in addons/ and those addons.json enables
  on NAME      enable an add-on: it starts with the server
  off NAME     disable an add-on

on and off only change addons.json, which a server that runs now does not see: use openwatch admin addon-on NAME and
addon-off NAME for that one. addons/README.md explains how to install an add-on.
`

// runAddons lists and switches the add-ons without a server.
func runAddons(args []string, stdout, stderr io.Writer) int {
	names := map[string]int{"": 0, "on": 1, "off": 1}
	command := ""
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	if want, known := names[command]; !known || len(args) != want {
		fmt.Fprint(stderr, addonsUsage)
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "openwatch addons:", err)
		return 1
	}
	p, err := adminPaths()
	if err != nil {
		return fail(err)
	}
	console := stderr
	if command == "" {
		console = io.Discard
	}
	log, err := logx.Open(console, filepath.Join(p.Logs, "addons.log"))
	if err != nil {
		if command != "" {
			return fail(err)
		}
		log = logx.New(io.Discard)
	}
	defer log.Close()
	game, _ := launcher.FindExecutable("", p.GamePathFile) // not known is fine: an add-on that needs it says so
	l := addons.New(app.AddonConfig(game, p, "", log))
	var text string
	switch command {
	case "":
		listAddons(stdout, l.List(), p)
		return 0
	case "on":
		text, err = l.Enable(args[0])
	case "off":
		text, err = l.Disable(args[0])
	}
	if err != nil {
		return fail(err)
	}
	fmt.Fprintln(stdout, text)
	return 0
}

// listAddons prints one line per add-on, "on |off  NAME  description", and indented lines under it.
func listAddons(w io.Writer, rows []addons.Row, p paths.Paths) {
	if len(rows) == 0 {
		fmt.Fprintf(w, "No add-on is installed in %s; addons/README.md says how to install one.\n", p.Addons)
		return
	}
	for _, r := range rows {
		state := "off"
		if r.Enabled {
			state = "on "
		}
		fmt.Fprintf(w, "%s  %-16s %s\n", state, r.Name, r.Description)
		more := func(label, text string) {
			if text != "" {
				fmt.Fprintf(w, "     %s%s\n", label, text)
			}
		}
		more("", r.Note)
		more("icon: ", r.Icon)
		more("icon dropped: ", r.IconNote)
	}
}
