// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// covdump prints the statescript node classes the server's runtime registry models, one class name per line; a class
// registered with the base behaviour only (Registry.Stub: the presentation roles' PresentationState / followOutOnly) gets
// a tab and "stub" after its name. With -ops it prints the expression evaluator's opcode table instead (expr.Opcodes:
// opcode, name and status, tab-separated); with -cvars the evaluator's config var table (expr.ConfigAnswers, its role rows
// resolved through the shipped role table: class, status, site and role, tab-separated).
// Example usage:
//
//	go run ./cmd/covdump > server_nodes.txt
//	go run ./cmd/covdump -ops > server_ops.txt
//	go run ./cmd/covdump -cvars > server_cvars.txt
package main

import (
	"flag"
	"fmt"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/roles"
)

func main() {
	ops := flag.Bool("ops", false, "print the expression opcode table")
	cvars := flag.Bool("cvars", false, "print the config var table")
	flag.Parse()
	if *cvars {
		for _, a := range expr.ConfigAnswerClasses(roles.Default()) {
			fmt.Printf("%s\t%s\t%s\t%s\n", a.Class, a.Status, a.Site, a.Role)
		}
		return
	}
	if *ops {
		for _, o := range expr.Opcodes {
			fmt.Printf("%d\t%s\t%s\n", o.Op, o.Name, o.Status)
		}
		return
	}
	r := nodes.New()
	for _, c := range r.Classes() {
		if r.Stub(c) {
			fmt.Println(c + "\tstub")
		} else {
			fmt.Println(c)
		}
	}
}
