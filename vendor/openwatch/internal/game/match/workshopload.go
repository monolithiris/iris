// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/workshop"
	"openwatch/internal/tasks"
)

// WorkshopSource is the Workshop's catalogue (generic settings 054, from the graph data) and its display names (the 0x0DE
// string assets, from the install), read once at the first match that runs a rule set and shared by every match after.
type WorkshopSource struct {
	// Open opens the install the display names are read from (gamedata.Source).
	Open func() (workshop.Opener, error)

	once  sync.Once
	cat   *workshop.Catalogue
	names *workshop.Names
	err   error
}

// Warm reads the catalogue and the names in the background now, so the first match that runs a rule set finds them read.
// MEASURED 2026-11-27 16:48:30 (live host, slow-tick-worst trace): that first read opened the install inside CreateMatch
// (casc OpenInstall, Bundle, BLTE) and held every running match's ticks for 1.3 s. What it reads is the same at any time
// (the graph data and the install do not change while the server runs), so a match gets what it would have read itself.
// A panic in it is logged, and does not end the server.
func (w *WorkshopSource) Warm(graphs *graph.Store, log tasks.Warner) {
	go tasks.Contain(log, "the Workshop's names", func() {
		if cat, names, err := w.load(graphs); err == nil {
			names.WarmTextGrammar()
			names.WarmLocales(cat, graphs)
		}
	})
}

// maxWorkshopLog bounds the executor lines a match logs.
const maxWorkshopLog = 300

func (w *WorkshopSource) load(graphs *graph.Store) (*workshop.Catalogue, *workshop.Names, error) {
	w.once.Do(func() {
		w.err = errors.New("reading the Workshop's names failed") // stands when a panic ends the read: once does not run it again
		w.cat, w.names, w.err = w.read(graphs)
	})
	return w.cat, w.names, w.err
}

func (w *WorkshopSource) read(graphs *graph.Store) (*workshop.Catalogue, *workshop.Names, error) {
	if w.Open == nil {
		return nil, nil, errors.New("no install to read the Workshop's names from")
	}
	o, err := w.Open()
	if err != nil {
		return nil, nil, err
	}
	cat, err := workshop.LoadCatalogue(graphs)
	if err != nil {
		return nil, nil, err
	}
	names, err := cat.LoadNames(o)
	return cat, names, err
}

type preparedWorkshop struct {
	executor *workshop.Executor
	names    *workshop.Names
	tree     *workshop.Tree
	coverage *workshop.Coverage
}

// PrepareWorkshop checks a numeric upload or compiles a text import for the lobby.
func (d *Deps) PrepareWorkshop(native json.RawMessage, text string) (json.RawMessage, error) {
	var nativeErr error
	if len(native) > 0 {
		var program json.RawMessage
		if program, nativeErr = d.prepareWorkshopNative(native); nativeErr == nil {
			return program, nil
		}
	}
	if text == "" {
		return nil, nativeErr
	}
	program, err := d.prepareWorkshopExport(text)
	if err != nil {
		return nil, errors.Join(nativeErr, err)
	}
	return program, nil
}

// prepareWorkshopNative compiles a numeric upload once: the script as the match takes it, with the built-in strings its rules
// name.
func (d *Deps) prepareWorkshopNative(native json.RawMessage) (json.RawMessage, error) {
	var script workshop.NativeScript
	if err := json.Unmarshal(native, &script); err != nil {
		return nil, err
	}
	script.Text = func(guid uint64) (string, error) { // the install is read only for a script that names a built-in string
		if d.Workshop == nil {
			return "", errors.New("no install to read the Workshop's names from")
		}
		_, names, err := d.Workshop.load(d.Graphs)
		if err != nil {
			return "", err
		}
		return names.String(guid)
	}
	if _, err := compileNativeScript(d, &script); err != nil {
		return nil, err
	}
	if len(script.Canned) == 0 {
		return bytes.Clone(native), nil
	}
	return json.Marshal(&script)
}

// ParseWorkshopSettings reads retail settings with the editor's text assets when available.
func (d *Deps) ParseWorkshopSettings(text string) (*workshop.SettingsBlock, error) {
	if d.Workshop != nil {
		if _, names, err := d.Workshop.load(d.Graphs); err == nil {
			return names.ParseSettings(text)
		}
	}
	return workshop.ParseSettings(text)
}

func (d *Deps) prepareWorkshopExport(text string) (json.RawMessage, error) {
	if d.Workshop == nil {
		return nil, errors.New("no install to read the Workshop's names from")
	}
	cat, names, err := d.Workshop.load(d.Graphs)
	if err != nil {
		return nil, err
	}
	script, err := workshop.PrepareText(cat, d.Graphs, names, d.Names, text)
	if err != nil {
		return nil, err
	}
	return json.Marshal(script)
}

func compileNativeWorkshop(deps *Deps, raw json.RawMessage) (*preparedWorkshop, error) {
	var script workshop.NativeScript
	if err := json.Unmarshal(raw, &script); err != nil {
		return nil, err
	}
	return compileNativeScript(deps, &script)
}

func compileNativeScript(deps *Deps, script *workshop.NativeScript) (*preparedWorkshop, error) {
	if script.Tree == nil || (script.Prepared == nil && len(script.Tree.Rules) == 0) {
		return nil, errors.New("the preset contains no numeric rules")
	}
	x, names, cov, err := workshop.CompileNative(deps.Graphs, deps.Names, script)
	if err != nil {
		return nil, err
	}
	return &preparedWorkshop{executor: x, names: names, tree: script.Tree, coverage: cov}, nil
}

// loadWorkshop runs the prepared rules. The debug file is imported before its rules run.
func (m *Match) loadWorkshop(preset *preparedWorkshop) {
	if preset == nil {
		payload := m.custom.WorkshopNative
		if len(payload) == 0 {
			path := m.deps.Settings.WorkshopFile
			if path == "" {
				return
			}
			file, err := os.ReadFile(path)
			if err == nil {
				payload, err = m.deps.PrepareWorkshop(nil, string(file))
			}
			if err != nil || len(payload) == 0 {
				m.warnf("workshop import: %v", err)
				return
			}
		}
		var err error
		preset, err = compileNativeWorkshop(m.deps, payload)
		if err != nil {
			m.warnf("workshop preset: %v", err)
			return
		}
	}
	m.startWorkshop(preset)
	skipped := slices.Sorted(maps.Keys(preset.coverage.NotBound))
	for _, name := range skipped[:min(len(skipped), 20)] {
		m.warnf("workshop: skipped rule %q: %s", name, preset.coverage.NotBound[name])
	}
	if len(skipped) > 20 {
		m.warnf("workshop: %d additional rules skipped", len(skipped)-20)
	}
	m.logf("workshop preset: %d rules (%s)", len(preset.tree.Rules), preset.coverage)
}

func (m *Match) startWorkshop(p *preparedWorkshop) {
	logged := 0
	p.executor.Logf = func(format string, args ...any) { // rule firings and graph errors; shortcut: capped, a looping script would flood the log
		switch {
		case strings.HasPrefix(format, "workshop: action graph %04X done"): // every action: it filled the cap in seconds
		case strings.Contains(format, "has waited") || strings.Contains(format, "goes on without") || strings.Contains(format, "still runs after"):
			m.logf(format, args...) // a stalled rule: always
		default:
			if logged++; logged <= maxWorkshopLog {
				m.logf(format, args...)
			}
		}
	}
	m.RunWorkshop(p.executor, p.names)
	m.ShowWorkshop(p.tree)
}
