// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package decode

import (
	"sort"

	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/graph"
)

func (d *Decoder) readState(r *reader, item *Instance, node *graph.Node, key int, payload func(string) (Payload, error)) error {
	if d.Codecs.IsSTEC(node.Class) {
		if !r.Bit() {
			return nil
		}
		active := r.Bit()
		p, err := payload(node.Class)
		if err != nil {
			return err
		}
		item.States[key] = StateRead{active, p}
		return nil
	}
	if r.Bit() {
		p, err := payload(node.Class)
		if err != nil {
			return err
		}
		item.States[key] = StateRead{true, p}
	} else {
		item.States[key] = StateRead{false, Payload{}}
	}
	return nil
}

func (d *Decoder) readOwnerStates(r *reader, item *Instance, frame *Frame, frameMS int, graphs map[int]int) error {
	g, err := d.graphOf(item.Graph)
	if err != nil {
		return err
	}
	frameTime := frame.CMFD * frameMS
	payload := func(class string) (Payload, error) {
		return d.ReadPayload(r.Reader, PayloadParams{class, frameTime, frameMS, true, frame.Full(), graphs, r.base})
	}
	if frame.Full() {
		for _, node := range g.OwnerStates() {
			if err := d.readState(r, item, node, node.State, payload); err != nil {
				return err
			}
		}
		return r.Err()
	}
	chosen := Mask(r.Reader, len(g.States))
	sort.Ints(chosen)
	for _, index := range chosen {
		node := g.States[index]
		if node == nil {
			return errf("instance %d: an owner delta sets state %d, which the data cannot read", item.ID, index)
		}
		if err := d.readState(r, item, node, index, payload); err != nil {
			return err
		}
	}
	return r.Err()
}

// readRemoteStates reads the states of an H = 0 frame: a full frame walks the
// networked m_remoteSyncNodes with X (an StEC class then Y), a delta has a mask over the raw list; then StAc (StEC) or
// A, and the payload with H = 0. States are keyed by their m_states index.
func (d *Decoder) readRemoteStates(r *reader, item *Instance, frame *Frame, frameMS int, graphs map[int]int) error {
	g, err := d.graphOf(item.Graph)
	if err != nil {
		return err
	}
	networked := g.RemoteStates()
	payload := func(class string) (Payload, error) {
		return d.ReadPayload(r.Reader, PayloadParams{class, 0, frameMS, false, frame.Full(), graphs, r.base})
	}
	if frame.Full() {
		for _, node := range networked {
			if !r.Bit() { // X = 0: off
				item.States[node.State] = StateRead{false, Payload{}}
				continue
			}
			if d.Codecs.IsSTEC(node.Class) {
				if r.Bit() { // Y
					active := r.Bit()
					p, err := payload(node.Class)
					if err != nil {
						return err
					}
					item.States[node.State] = StateRead{active, p}
				}
			} else if r.Bit() {
				p, err := payload(node.Class)
				if err != nil {
					return err
				}
				item.States[node.State] = StateRead{true, p}
			} else {
				item.States[node.State] = StateRead{false, Payload{}}
			}
		}
		return r.Err()
	}
	chosen := Mask(r.Reader, len(g.RemoteNodes))
	sort.Ints(chosen)
	for _, index := range chosen {
		node := g.RemoteNodes[index]
		isNetworked := false
		for _, n := range networked {
			isNetworked = isNetworked || n == node
		}
		if node == nil || !isNetworked {
			return errf("instance %d: an H=0 delta sets remote index %d, it has no bits", item.ID, index)
		}
		if err := d.readState(r, item, node, node.State, payload); err != nil {
			return err
		}
	}
	return r.Err()
}

func (d *Decoder) readEvents(r *reader, item *Instance, frame *Frame, frameMS int) error {
	g, err := d.graphOf(item.Graph)
	if err != nil {
		return err
	}
	statesBits := g.StatesBits()
	time := frame.CMFD * frameMS
	var events []EventRead
	for {
		code := int(r.Bits(2))
		if code == eventEnd || r.Err() != nil {
			break
		}
		param := 1
		if code == eventWithParam {
			if r.Bit() {
				param = 0
			} else {
				param = codecs.WU16(r.Reader)
			}
		}
		state := int(r.Bits(statesBits))
		if !r.Bit() {
			positive := r.Bit()
			step := codecs.WVar(r.Reader)
			if !positive {
				step = -step
			}
			time += step
		}
		events = append(events, EventRead{time, state, code == eventFinish, param})
	}
	item.Events, item.HasEvents = events, true
	return r.Err()
}
