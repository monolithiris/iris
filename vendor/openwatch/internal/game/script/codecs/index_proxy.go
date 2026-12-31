// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package codecs

import "openwatch/internal/bits"

// IndexProxy is a section number and the reference to the state that made it.
type IndexProxy struct {
	Section         int
	Entity          uint32
	Instance, State int
}

// ReadIndexProxy reads the section of an instance descriptor and its source references.
func ReadIndexProxy(r *bits.Reader) *IndexProxy {
	if !r.Bit() {
		return nil
	}
	proxy := &IndexProxy{Section: WVar(r)}
	for n := WU16(r); n > 0 && r.Err() == nil; n-- {
		entity := r.EntityID()
		if entity == 0 || entity&0x1FFFFFFF == 0x1FFFFFFF {
			continue
		}
		instance, state := WVar(r), WVar(r)
		if proxy.Entity == 0 {
			proxy.Entity, proxy.Instance, proxy.State = entity, instance, state
		}
	}
	return proxy
}

// WriteIndexProxy writes the section and the single source of a child, no source when Entity is 0 (ReadIndexProxy reads an
// empty list so).
func WriteIndexProxy(out *bits.Writer, proxy *IndexProxy) {
	out.Bit(proxy != nil)
	if proxy != nil {
		out.VarB(uint64(proxy.Section))
		if proxy.Entity == 0 {
			out.WU16(0)
			return
		}
		out.WU16(1)
		out.EntityID(proxy.Entity)
		out.VarB(uint64(proxy.Instance))
		out.VarB(uint64(proxy.State))
	}
}
