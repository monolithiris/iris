// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript_test

import (
	"reflect"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/statescript"
)

// An anim's payload carries a playing clip's time since it began, in the owner's frame and in a remote one, as the client's
// writer sends it, and reads back
// by the client's table to the same. After commit 5daa1767 (layout_test.go's anim cases).
func TestAnAnimsPayloadCarriesItsClipsTime(t *testing.T) {
	t.Parallel()
	e := writer(t)
	const class = "STUStatescriptStateAnim"
	for _, c := range []struct {
		owner bool
		in    statescript.Payload
		bits  int
		want  decode.Payload
	}{
		{true, statescript.Payload{"counter": 2}, 5, decode.Payload{"counter": 2}},
		{true, statescript.Payload{"counter": 2, "clip": true}, 6, decode.Payload{"counter": 2, "clip": true, "time": 0}},
		{true, statescript.Payload{"counter": 2, "clip": true, "time": 430}, 24, decode.Payload{"counter": 2, "clip": true, "time": 430}},
		{false, statescript.Payload{"counter": 2, "clip": true, "time": 430}, 24, decode.Payload{"counter": 2, "clip": true, "time": 430}},
		{false, statescript.Payload{"counter": 2, "clip": true, "since": 569}, 24, decode.Payload{"counter": 2, "clip": true, "time": 430}}, // of the frame's end, 1000
	} {
		out := &bits.Writer{}
		var err error
		if c.owner {
			err = e.WritePayload(out, class, c.in, 1000, 16)
		} else {
			err = statescript.WriteRemotePayload(e, out, class, c.in, true, 1000)
		}
		if err != nil {
			t.Fatalf("%v: %v", c.in, err)
		}
		if out.Len() != c.bits {
			t.Errorf("%v (owner %v): %d bits, want %d", c.in, c.owner, out.Len(), c.bits)
		}
		raw, _ := out.Bytes()
		d := &decode.Decoder{Codecs: e.Codecs}
		got, err := d.ReadPayload(bits.NewReader(raw), decode.PayloadParams{Class: class, FrameTime: 1000, FrameMS: 16, Owner: c.owner, Full: true})
		if err != nil {
			t.Fatalf("%v: read: %v", c.in, err)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v (owner %v) reads back as %v, want %v", c.in, c.owner, got, c.want)
		}
	}
}
