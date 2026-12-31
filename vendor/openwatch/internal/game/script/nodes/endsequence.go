// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The sequence at the end of a match. Graph 0x180A runs it on the mode entity; the match phase graph 0xCBB, which is under every
// mode graph that has one, launches it. It waits for the message 0x695 (pos 4), lists its steps (pos 12 and 19 to 21) and plays
// the scripts of each on the mode entity for the step's time. The classes are stubs in the client (the for-each's enter 0xd45b80,
// the play state's 0xd4c030, which only clears two words), so the server does the work, in a world that knows its entities (the
// mode's); elsewhere the nodes are plain. The mode's world (modescript) answers the steps' maps and lists (STUConfigVarObject,
// STUConfigVarArrayDeep), and the list grows by the second ArrayAdd class (entity_lists.go). The steps run one at a time (
// pos 42 over pos 41: the for-each foreach.go begins the play state in each step's scope), a fade of the screen moves it to the next step (pos 46 to pos 51), and after the last one it orders the
// end of the match (pos 22, matchend.go).

func registerEndSequence(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &screenFade{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateUXFadePresenter)
}

// The screen fade's timers: the screen is dark (its plug), the hold is over (the done bit), and the fade is over.
const (
	fadeDark = 1
	fadeOver = 2
	fadeDone = 3
)

// screenFade is STUStatescriptStateUXFadePresenter (client enter 0xad73d0): the screen goes dark over m_fadeInDuration, stays so
// for m_fadeLength and lights again over m_fadeOutDuration, all in seconds (0.3, 0.1 and 0.3 between the steps of a match's end,
// 0x180A pos 46). m_finishedFadeInPlug takes the graph on while it is dark, there to
// its next step (pos 51). The client's update (0xad76d0) sets the done byte (+0x470) when the hold has run out, only when the
// node has a hold (its +0x168); its timer (0xad7be0) sets it on timer 1, the server's bit; once done the screen lights again
// over the fade-out and the state ends itself (vt+0x138, a finish as grapple.go's arrival). With no hold the fade stays dark
// until the server's bit. The payload is that done byte, which the client's read posts as its timer 1. HYPOTHESIS, the C++
// server's reading (world_end.cpp): the plug at the end of the fade-in, the end after the three times; supported by C++
// session 19, whose sequence ended 56.25 s after the end's stage, the steps' seconds and four fade-ins of 0.3 s; refuted by a
// sequence whose steps are off by the fade's length.
type screenFade struct {
	runtime.Base
	done bool
}

// OnBegin starts the fade's clock in every world: the client's class times itself on any entity (its update 0xad76d0 and
// timer 0xad7be0 read no entity), and ends itself after the fade-out (vt+0x138). A server that kept it on (it ran only in a
// world that knows its entities) began it again on the client with every frame: the Tutorial's player graph 0xB40 n109 (s49,
// 0.3 + 0.6 + 0.3 s) rolled back every 1.2 s and the screen flashed black (live 2026-10-30, 74 ss_rollback k1i27s49).
func (f *screenFade) OnBegin() {
	f.done = false
	in := f.seconds(stuname.M_fadeInDuration)
	f.TimerAt(in, fadeDark, false)
	if f.Field(stuname.M_fadeLength) != nil {
		f.TimerAt(in+f.seconds(stuname.M_fadeLength), fadeDone, false)
	}
}

// Payload is the done byte (+0x470).
func (f *screenFade) Payload() runtime.Payload { return runtime.Payload{"value": f.done} }

// seconds is a time field of the node in ms; none is 0.
func (f *screenFade) seconds(field string) int {
	if cfg := f.Field(field); cfg != nil {
		return max(secondsToMS(f.Evaluate(cfg, false)), 0)
	}
	return 0
}

func (f *screenFade) Timer(param int) {
	switch param {
	case fadeDark:
		f.Inst.Follow(f.Node, stuname.M_finishedFadeInPlug, f.State)
	case fadeDone:
		f.done = true
		f.TimerAt(f.seconds(stuname.M_fadeOutDuration), fadeOver, false)
	case fadeOver:
		f.RequestFinish(0)
	}
}
