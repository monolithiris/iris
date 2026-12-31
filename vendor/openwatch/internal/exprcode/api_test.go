// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package exprcode_test

import (
	"bytes"
	"reflect"
	"slices"
	"testing"

	"openwatch/internal/exprcode"
)

func TestInternalImportAssemblesDetachedValue(t *testing.T) {
	in := exprcode.Input{
		Root: &exprcode.Node{Op: exprcode.If, Args: []*exprcode.Node{
			{Op: exprcode.Dynamic8, Index: 0}, {Op: exprcode.Float, Index: 0}, {Op: exprcode.Config, Index: 0},
		}},
		Tables:        exprcode.Tables{FloatBits: []uint32{0x80000000, 0x7FC01234}, Dynamics: []int{1}, Configs: []int{-1}},
		InstanceCount: 2, CallerScope: "public-import-scope", Mode: exprcode.ValueMode,
	}
	program, err := exprcode.Assemble(in)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{8, 0, 4, 6, 6, 0, 1, 4, 14, 0, 0}
	if !bytes.Equal(program.Code, want) || program.CallerScope != in.CallerScope || !reflect.DeepEqual(program.Tables, in.Tables) {
		t.Fatalf("got public program %+v, want code %X and exact supplied tables/scope", program, want)
	}
	program.Tables.FloatBits[0] = 0
	program.Tables.Dynamics[0] = 0
	program.Tables.Configs[0] = 0
	if !slices.Equal(in.Tables.FloatBits, []uint32{0x80000000, 0x7FC01234}) || !slices.Equal(in.Tables.Dynamics, []int{1}) || !slices.Equal(in.Tables.Configs, []int{-1}) {
		t.Fatal("public program tables alias caller input")
	}
}

func TestInternalImportRefusesReferenceAuthoringWithoutCandidate(t *testing.T) {
	program, err := exprcode.Assemble(exprcode.Input{Root: &exprcode.Node{Op: exprcode.Config}, Tables: exprcode.Tables{Configs: []int{-1}}, CallerScope: "public-import-scope", Mode: exprcode.ReferenceMode})
	if err == nil || !reflect.DeepEqual(program, exprcode.Program{}) {
		t.Fatalf("got reference-mode candidate %+v, %v, want zero program and refusal", program, err)
	}
}
