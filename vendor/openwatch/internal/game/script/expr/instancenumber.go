// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

// InstanceNumberClass is the number of the graph instance the evaluation runs in.
// The key m_scriptGUID and the entity m_entity
// pick the instance: when the key is 0 or the entity is invalid the answer is
// Int(ctx vt+0xF8), the evaluating instance's slot 31 =
// state handles carry. Written with (type 2, int). The keyed form
// (key and entity both set: ctx vt+0x90 entity table, a component's instance list, by key, that instance's
// number) is unused in the install and stays unanswered.
const InstanceNumberClass = "STUConfigVarGetStatescriptInstanceID"

// InstanceNumbered is a context that knows the number of the instance it evaluates in (the id its state handles carry).
type InstanceNumbered interface {
	InstanceNumber() (int, bool)
}

// instanceNumberIn is ctx's instance number through the contexts that wrap it.
func instanceNumberIn(ctx Context) (int, bool) {
	n, ok := ctx.(InstanceNumbered)
	if !ok {
		return 0, false
	}
	return n.InstanceNumber()
}

func instanceNumber(o Config, ctx Context) (Value, bool) {
	if o["m_scriptGUID"] != nil && o["m_entity"] != nil {
		key := Evaluate(o["m_scriptGUID"], ctx)
		if Truthy(key) && ValidEntity(ToEntity(Evaluate(o["m_entity"], ctx))) {
			return nil, false // the keyed form: another instance's number, unanswered
		}
	}
	id, ok := instanceNumberIn(ctx)
	if !ok {
		return nil, false
	}
	return int(int16(id)), true
}

// InstanceNumber implements InstanceNumbered through the context underneath.
func (c overlayContext) InstanceNumber() (int, bool) { return instanceNumberIn(c.Context) }

// InstanceNumber implements InstanceNumbered through the context underneath.
func (f foldContext) InstanceNumber() (int, bool) { return instanceNumberIn(f.Context) }
