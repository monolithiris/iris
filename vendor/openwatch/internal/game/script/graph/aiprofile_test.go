// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph_test

import (
	"strings"
	"testing"

	"openwatch/internal/game/script/graph"
)

func TestAnAIBodyUsesItsControllersAuthoredDifficultyProfile(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[],"entities":{
		"0x0400000000000010":{"controller":"0x0400000000000011","graphs":[]},
		"0x0400000000000011":{"graphs":[],"componentFields":{"STUAIBehaviorComponent":{
		"m_difficultyProfiles":[{"m_difficultyID":"0x0D8000000000195E","m_tuning":"0x0B50000000000002"}]}}}},
		"records":{
		"0x0B50000000000001":{"$":"STUAITuning","m_valMap":{"$":"map","entries":[
		{"value":{"m_identifier":"0x0D80000000001961","m_val":4}},
		{"value":{"m_identifier":"0x0D80000000001D62","m_val":15}}]}},
		"0x0B50000000000002":{"$":"STUAITuning","m_parentTuning":"0x0B50000000000001",
		"m_valMap":{"$":"map","entries":[{"value":{"m_identifier":"0x0D80000000001961","m_val":0,"m_bInherited":0}}]}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	values, err := store.AIDifficultyProfile(0x0400000000000010, 0x0D8000000000195E)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := values[0x0D80000000001961]; !ok || got != 0 {
		t.Fatalf("explicit zero did not override the parent: %v", values)
	}
	if got := values[0x0D80000000001D62]; got != 15 {
		t.Fatalf("inherited value = %v, want 15", got)
	}
	other, err := store.AIDifficultyProfile(0x0400000000000010, 0x0D80000000001960)
	if err != nil || other != nil {
		t.Fatalf("unknown difficulty silently chose another profile: %v, %v", other, err)
	}
}

func TestAnAIProfileCycleReturnsAnError(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[],"entities":{
		"0x0400000000000011":{"graphs":[],"componentFields":{"STUAIBehaviorComponent":{
		"m_difficultyProfiles":[{"m_difficultyID":"0x0D8000000000195E","m_tuning":"0x0B50000000000001"}]}}}},
		"records":{"0x0B50000000000001":{"$":"STUAITuning","m_parentTuning":"0x0B50000000000001","m_valMap":{"$":"map","entries":[]}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AIDifficultyProfile(0x0400000000000011, 0x0D8000000000195E); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("cyclic profile error = %v", err)
	}
}

// An entity definition is read when it is first asked for, and is the same each time and in Entities; one that a player moves into
// (a mover, first person, statescript and a model, as the RIP-Tire) is still a body from the start; a definition that is no JSON
// still fails the parse.
func TestEntityDefinitionsAreReadWhenAskedFor(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[],"entities":{
		"0x0400000000000010":{"name":"plain","components":["STUModelComponent"],"children":["0x0400000000000011"],"graphs":[{"graph":7}]},
		"0x0400000000000012":{"name":"tire","components":["STUFirstPersonComponent","STUStatescriptComponent","STUModelComponent"],
		"mover":{"m_radius":0.5},"graphs":[]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	e, ok := store.EntityDef(0x0400000000000010)
	if !ok || e.Name != "plain" || !e.Has("STUModelComponent") || len(e.Children) != 1 || e.Children[0] != 0x0400000000000011 ||
		len(e.Graphs) != 1 || e.Graphs[0].Graph != 7 {
		t.Fatalf("plain: %+v %v", e, ok)
	}
	again, _ := store.EntityDef(0x0400000000000010)
	if again.Name != e.Name || &again.Components[0] != &e.Components[0] {
		t.Fatal("asked twice, read twice")
	}
	if _, ok := store.EntityDef(0x0400000000000099); ok {
		t.Fatal("a definition the data has not")
	}
	if all := store.Entities(); len(all) != 2 || all[0x0400000000000012].Name != "tire" {
		t.Fatalf("Entities: %v", all)
	}
	if b, ok := store.Bodies()[0x0400000000000012]; !ok || !b.NPC || b.Name != "tire" {
		t.Fatalf("the tire is no body: %+v %v", b, ok)
	}
	if _, ok := store.Bodies()[0x0400000000000010]; ok {
		t.Fatal("the plain definition became a body")
	}
	if _, err := graph.Parse([]byte(`{"graphs":[],"entities":{"0x0400000000000010":{"name":}}}`)); err == nil {
		t.Fatal("a definition that is no JSON parsed")
	}
}
