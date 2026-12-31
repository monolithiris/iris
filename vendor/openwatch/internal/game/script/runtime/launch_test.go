// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

const launchedVar = 0x21

// launchRig is a component of entity 1 that runs graph 1, whose one node is an EntryPlayScript.
func launchRig(t *testing.T) (*Component, *Instance) {
	t.Helper()
	c, inst, _ := orderRig(t, nil, nil, `{"pos": 0, "rid": 0, "class": "`+playEntryClass+`", "fields": {}}`)
	return c, inst
}

// launches are the launch events that wait on an instance.
func launches(inst *Instance) []*Event {
	var out []*Event
	for _, e := range inst.Queue() {
		if e.Kind == Message {
			out = append(out, e)
		}
	}
	return out
}

func TestALaunchFollowsItsPolicy(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                 string
		policy               int
		running              bool
		none, same, survives bool // no instance returned; the running one returned; the running one is still there
	}{
		{"keep, running", LaunchKeep, true, true, false, true},
		{"another, running", LaunchAnother, true, false, false, true},
		{"hand over, running", LaunchHandOver, true, false, true, true},
		{"restart, running", LaunchRestart, true, false, false, false},
		{"an unknown number, running", 9, true, false, false, true},
		{"keep", LaunchKeep, false, false, false, false},
		{"another", LaunchAnother, false, false, false, false},
		{"hand over", LaunchHandOver, false, false, false, false},
		{"restart", LaunchRestart, false, false, false, false},
	} {
		c, first := launchRig(t)
		g := first.Graph
		if !tc.running {
			c.Destroy(first)
		}
		params := &Params{ByID: map[int]expr.Value{5: 6}}
		got := c.Launch(Launch{Graph: g, Policy: tc.policy, Sender: 40, Params: params,
			Schema: []VarValue{{Scope: expr.InstanceScope, ID: launchedVar, Value: 77}}})
		if (got == nil) != tc.none || (got == first) != tc.same {
			t.Fatalf("%s: returned %v, the running one is %v", tc.name, got, first)
		}
		if there := c.Instance(first.ID) == first; there != tc.survives {
			t.Errorf("%s: the running instance is there: %v, want %v", tc.name, there, tc.survives)
		}
		if got == nil {
			if len(launches(first)) != 0 {
				t.Errorf("%s: the running instance got the launch", tc.name)
			}
			continue
		}
		if v := got.FindVar(expr.InstanceScope, launchedVar, false); v == nil || v.Value() != 77 {
			t.Errorf("%s: the start value was not written", tc.name)
		}
		events := launches(got)
		if len(events) != 1 || events[0].Message.Sender != 40 || events[0].Message.Params == params || events[0].Message.Params.ByID[5] != 6 {
			t.Errorf("%s: the entry got %d launches, want one of sender 40 with its own copy of the parameters", tc.name, len(events))
		}
	}
}

func TestALaunchedInstanceBelongsToTheOneBehindIt(t *testing.T) {
	t.Parallel()
	named := []VarValue{{Scope: expr.InstanceScope, ID: OwnerVar, Value: expr.Entity{ID: 50}}}
	for _, tc := range []struct {
		name               string
		instigator, sender uint32
		schema             []VarValue
		want               uint32
	}{
		{"the instigator", 30, 40, nil, 30},
		{"no valid instigator", ^uint32(0), 40, nil, 40},
		{"neither", 0, 0, nil, 1},
		{"named by the launch", 30, 40, named, 50},
	} {
		c, first := launchRig(t)
		got := c.Launch(Launch{Graph: first.Graph, Policy: LaunchAnother, Instigator: tc.instigator, Sender: tc.sender, Schema: tc.schema})
		if got.Owner != tc.want || got.FindVar(expr.InstanceScope, OwnerVar, false).Value() != (expr.Entity{ID: tc.want}) {
			t.Errorf("%s: owner %d, want %d", tc.name, got.Owner, tc.want)
		}
	}
	if named[0].Value != (expr.Entity{ID: 50}) {
		t.Error("the launch's own values were changed")
	}
}

func TestAFullComponentTakesNoNewInstance(t *testing.T) {
	t.Parallel()
	c, first := launchRig(t)
	l := Launch{Graph: first.Graph, Policy: LaunchAnother}
	for n := 1; n < MaxMade; n++ {
		if c.Launch(l) == nil {
			t.Fatalf("a component of %d instances refused one", n)
		}
	}
	if c.Launch(l) != nil {
		t.Errorf("a component of %d instances took one more", MaxMade)
	}
	l.Policy = LaunchHandOver
	if c.Launch(l) != first {
		t.Error("a full component did not hand the launch to the instance that runs")
	}
}

func TestStoppingAChildLeavesItStopped(t *testing.T) {
	t.Parallel()
	c, root := launchRig(t)
	child, err := c.Create(root.Graph, NoID, root, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	below, err := c.Create(root.Graph, NoID, child, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Stop(child) || !child.Stopped || c.Instance(child.ID) != child || c.Instance(below.ID) != nil {
		t.Error("a stopped child is to stay on the component, stopped, without the instance below it")
	}
	if c.Stop(child) || c.Stop(nil) {
		t.Error("a stopped instance or none was stopped again")
	}
	if !c.Stop(root) || c.Instance(root.ID) != nil {
		t.Error("a stopped root is still on the component")
	}
}
