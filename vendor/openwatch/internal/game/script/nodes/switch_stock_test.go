// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"fmt"
	"testing"
)

// switchTaken runs an ActionSwitch whose cases (values given; "" = no m_value) lead to SetVars of variables 11, 12, 13 and
// whose default leads to variable 19, and reports which of them were set.
func switchTaken(t *testing.T, value string, every, byIndex bool, cases ...string) []bool {
	t.Helper()
	list := ""
	for i, v := range cases {
		if i > 0 {
			list += ", "
		}
		field := ""
		if v != "" {
			field = `, "m_value": ` + v
		}
		list += fmt.Sprintf(`{"$": "STUStatescriptOutputPlugCase", "links": [[%d, "m_inPlug"]]%s}`, 2+i, field)
	}
	fields := `, "m_casePlugs": [` + list + `], "m_defaultPlug": ` + outPlugTo(5)
	if value != "" {
		fields += `, "m_switchValue": ` + value
	}
	if every {
		fields += `, "m_allowMultipleOutputPulses": ` + intVar(1)
	}
	if byIndex {
		fields += `, "m_nullCaseBehavior": 1`
	}
	inst := entryThen(t, nil, actionNode(1, "STUStatescriptActionSwitch", fields), nil,
		setVarThen(2, 11, 1, -1), setVarThen(3, 12, 1, -1), setVarThen(4, 13, 1, -1), setVarThen(5, 19, 1, -1))
	return []bool{varIs(inst, 11, 1), varIs(inst, 12, 1), varIs(inst, 13, 1), varIs(inst, 19, 1)}
}

// Catches ActionSwitch reading unanswered values as no value, stopping at the first match with m_allowMultipleOutputPulses set, or a case
// without m_value standing for anything but 0 (client Execute: temporaries preset Int 0, index only
// with m_nullCaseBehavior 1, the walk goes on after a match while +0xa0 is true).
func TestActionSwitchFollowsTheClientMatch(t *testing.T) {
	t.Parallel()
	check := func(name string, got []bool, want ...bool) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("%s: taken %v, want %v (cases 11 12 13, default 19)", name, got, want)
		}
	}
	check("no value matches case 0", switchTaken(t, "", false, false, intVar(3), intVar(0), intVar(0)), false, true, false, false)
	check("every match", switchTaken(t, intVar(0), true, false, intVar(3), intVar(0), intVar(0)), false, true, true, false)
	check("case without value is 0", switchTaken(t, intVar(0), false, false, intVar(3), "", intVar(0)), false, true, false, false)
	check("by index", switchTaken(t, intVar(2), false, true, "", "", ""), false, false, true, false)
	check("default", switchTaken(t, intVar(7), false, false, intVar(3), "", intVar(0)), false, false, false, true)
}
