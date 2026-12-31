// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"fmt"
	"os"
	"reflect"
	"sort"
	"sync"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
)

// The read audit: with OW_READAUDIT set to a file, every Instance.Evaluate / EvaluateRef of a node's own config-var field is
// checked against the stock read of that (class, field) (read_slots.csv, StockReadsRef), and each pair read the other way
// is written once to the file (class, field, the server's read, the stock read, a caller). It finds the call sites that
// read a field by value where stock reads its reference, or the reverse; ReadAuditHook lets a test do the same.

// ReadAuditHook, when set, is called for every audited read that disagrees with the table.
var ReadAuditHook func(class, field string, byRef bool)

var (
	auditFile = os.Getenv("OW_READAUDIT")
	auditMu   sync.Mutex
	auditSeen = map[string]bool{}
	auditIdx  sync.Map // *graph.Graph -> map[uintptr][2]string
)

// The audit tells a node's fields apart by their maps: it keeps the graph data's copies apart (data.ShareIdentical).
func init() {
	if auditFile != "" {
		data.ShareIdentical = false
	}
}

func fieldsIndex(g *graph.Graph) map[uintptr][2]string {
	if v, ok := auditIdx.Load(g); ok {
		return v.(map[uintptr][2]string)
	}
	idx := map[uintptr][2]string{}
	for _, n := range g.Nodes {
		if n == nil {
			continue
		}
		for name, f := range n.Fields {
			if o, ok := f.(data.Object); ok && len(o) > 0 {
				idx[reflect.ValueOf(o).Pointer()] = [2]string{n.Class, name}
			}
		}
	}
	auditIdx.Store(g, idx)
	return idx
}

func (i *Instance) auditRead(cfg any, byRef bool) {
	if auditFile == "" && ReadAuditHook == nil || i.Graph == nil {
		return
	}
	o, ok := cfg.(data.Object)
	if !ok || len(o) == 0 {
		return
	}
	cf, ok := fieldsIndex(i.Graph)[reflect.ValueOf(o).Pointer()]
	if !ok {
		return
	}
	stock, known := StockReadsRef(cf[0], cf[1])
	if !known || stock == byRef {
		return
	}
	if ReadAuditHook != nil {
		ReadAuditHook(cf[0], cf[1], byRef)
	}
	if auditFile == "" {
		return
	}
	key := cf[0] + "," + cf[1]
	auditMu.Lock()
	defer auditMu.Unlock()
	if auditSeen[key] {
		return
	}
	auditSeen[key] = true
	read := map[bool]string{true: "ref", false: "value"}
	f, err := os.OpenFile(auditFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s,%s,server %s,stock %s,%s\n", cf[0], cf[1], read[byRef], read[stock], caller())
}

// caller is the first frame outside the runtime's evaluate path.
func caller() string {
	pcs := make([]uintptr, 12)
	n := runtimeCallers(4, pcs)
	frames := framesOf(pcs[:n])
	if len(frames) > 0 {
		return frames[0]
	}
	return "?"
}

// GuardReads sets ReadAuditHook for a test binary (its TestMain): every node field read the other way than stock is kept,
// and the returned func lists them (class field server-read), once each, sorted.
func GuardReads() func() []string {
	data.ShareIdentical = false // see init: the guard tells a node's fields apart by their maps
	var mu sync.Mutex
	seen := map[string]bool{}
	ReadAuditHook = func(class, field string, byRef bool) {
		read := map[bool]string{true: "by reference", false: "by value"}[byRef]
		mu.Lock()
		seen[class+" "+field+" read "+read] = true
		mu.Unlock()
	}
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		var out []string
		for k := range seen {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
}
