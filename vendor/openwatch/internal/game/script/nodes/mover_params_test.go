// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// linkWorld keeps the eye offsets it is given.
type linkWorld struct {
	runtime.BaseWorld
	offset map[uint32]float64
}

func (w *linkWorld) SetEyeOffset(entity uint32, offset float64) bool {
	if w.offset == nil {
		w.offset = map[uint32]float64{}
	}
	w.offset[entity] = offset
	return true
}

const selfCfg = `{"$": "STUConfigVarGetOwner"}`

// STUStatescriptActionForcePathdataInvalidateEntity is a presentation class: the role
// table files it under presentation.*, and the action only follows its out plug.
func TestTheLinkActionIsPresentationAndFollowsItsOutPlug(t *testing.T) {
	t.Parallel()
	if c := roles.Default().Class("presentation.BE90513A"); c != stuname.STUStatescriptActionForcePathdataInvalidateEntity {
		t.Fatalf("presentation.BE90513A names %s", c)
	}
	_, inst := rigOn(t, &linkWorld{}, []int{0},
		node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(1)),
		actionNode(1, stuname.STUStatescriptActionForcePathdataInvalidateEntity, `, "m_entityID": `+selfCfg+`, "m_outPlug": `+outPlugTo(2)),
		setVarThen(2, 50, 1, -1))
	inst.State(0).Begin(0)
	if !varIs(inst, 50, 1) {
		t.Fatal("the link action did not follow its out plug")
	}
}

// STUStatescriptStateOverrideCharacterHeight writes m_heightOffset into its target's eye offset at its begin and whenever the value changes, and
// 0 at its end.
func TestTheEyeOffsetStateGivesItsValueWhileOn(t *testing.T) {
	t.Parallel()
	w := &linkWorld{}
	_, inst := rigOn(t, w, []int{0}, node(0, 0, stuname.STUStatescriptStateOverrideCharacterHeight, `, "m_target": `+selfCfg+`, "m_heightOffset": `+dynamicVar(40)))
	writeVar(inst, 40, -0.5)
	inst.State(0).Begin(0)
	if got := w.offset[victim]; got != -0.5 {
		t.Fatalf("the offset at the begin is %v, want -0.5", got)
	}
	writeVar(inst, 40, -0.8)
	inst.Comp.RunFrame(1, nil)
	if got := w.offset[victim]; got != float64(float32(-0.8)) {
		t.Fatalf("the offset after the value changed is %v, want -0.8", got)
	}
	inst.State(0).End(true)
	if got := w.offset[victim]; got != 0 {
		t.Fatalf("the offset after the end is %v, want 0", got)
	}
}
